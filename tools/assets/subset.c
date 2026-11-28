/* Local build-only font subset tool. Preserve layout closure and verify cmap. */
#include <hb.h>
#include <hb-subset.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <errno.h>

static int codepoint(const char **p, unsigned long *out) {
    char *end;
    const char *start=*p;
    if (strspn(start,"0123456789abcdefABCDEF")==0) return 0;
    errno=0;
    *out=strtoul(start,&end,16);
    if(errno||end-start>6||*out>0x10ffff) return 0;
    *p=end;
    return 1;
}
int main(int argc,char **argv) {
    if(argc!=4) {fputs("usage: subset INPUT OUTPUT U+RANGES\n",stderr);return 2;}
    hb_blob_t *blob=hb_blob_create_from_file_or_fail(argv[1]);
    if(!blob) return 1;
    hb_face_t *face=hb_face_create(blob,0);
    hb_subset_input_t *input=hb_subset_input_create_or_fail();
    hb_set_t *available=hb_set_create(), *expected=hb_set_create(), *actual=hb_set_create();
    hb_face_t *subset=NULL;hb_blob_t *result=NULL;
    FILE *file=NULL;int rc=1;
    if(!input||!hb_face_get_glyph_count(face)) goto done;
    hb_set_t *unicodes=hb_subset_input_unicode_set(input);
    const char *p=argv[3];
    do {
        unsigned long first,last;
        if(strncmp(p,"U+",2)) goto done;
        p+=2;if(!codepoint(&p,&first))goto done;
        last=first;
        if(*p=='-'){p++;if(!codepoint(&p,&last)||last<first)goto done;}
        hb_set_add_range(unicodes,first,last);
        if(!*p)break;
        if(*p++!=','||!*p)goto done;
    }while(1);
    hb_face_collect_unicodes(face,available);
    hb_set_set(expected,unicodes);hb_set_intersect(expected,available);
    if(hb_set_is_empty(expected))goto done;
    /* Retain all requested script/feature tags; HarfBuzz closes over glyphs. */
    /* clear then invert, since default set may already be inverted */
    hb_set_clear(hb_subset_input_set(input,HB_SUBSET_SETS_LAYOUT_FEATURE_TAG));
    hb_set_invert(hb_subset_input_set(input,HB_SUBSET_SETS_LAYOUT_FEATURE_TAG));
    hb_set_clear(hb_subset_input_set(input,HB_SUBSET_SETS_LAYOUT_SCRIPT_TAG));
    hb_set_invert(hb_subset_input_set(input,HB_SUBSET_SETS_LAYOUT_SCRIPT_TAG));
    subset=hb_subset_or_fail(face,input);
    if(!subset)goto done;
    hb_face_collect_unicodes(subset,actual);
    if(!hb_set_is_subset(expected,actual))goto done;
    result=hb_face_reference_blob(subset);
    unsigned int size=0;const char *data=hb_blob_get_data(result,&size);
    if(!size||size>8u*1024*1024)goto done;
    file=fopen(argv[2],"wbx");
    if(!file)goto done;
    if(fwrite(data,1,size,file)!=size)goto done;
    if(fclose(file)){file=NULL;goto done;}file=NULL;
    printf("retained requested source codepoints: %u; source glyphs: %u; subset glyphs: %u\n",hb_set_get_population(expected),hb_face_get_glyph_count(face),hb_face_get_glyph_count(subset));
    rc=0;
done:
    if(file)fclose(file);
    if(rc)fputs("font subsetting or coverage verification failed\n",stderr);
    if(result)hb_blob_destroy(result);
    if(subset)hb_face_destroy(subset);
    hb_set_destroy(actual);hb_set_destroy(expected);hb_set_destroy(available);
    if(input)hb_subset_input_destroy(input);
    hb_face_destroy(face);hb_blob_destroy(blob);
    return rc;
}
