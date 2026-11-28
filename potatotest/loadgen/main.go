// Command loadgen exercises only a local POTATOTEST++ listener.
// Fixed-size latency histograms and bounded response reads avoid unbounded
// measurement memory. One reusable HTTP/1.1 connection per worker.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const maxBody = 2 << 20
const binWidth = 50 * time.Microsecond
const bins = 20001

type route struct{ path, marker string }

func routes(mode string) []route {
	if mode == "mixed" {
		return []route{
			{"/strict/en/blog/synthetic-00000?view=terminal", "identifier00000"},
			{"/strict/ar/blog/synthetic-00333?view=lightweight", "identifier00333"},
			{"/strict/en/search?q=corpuspotato%20identifier00333", "/strict/en/blog/synthetic-00333"},
			{"/strict/bn/search?q=corpuspotato", "/strict/bn/blog/synthetic-00000"},
			{"/strict/api/v1/en/articles/synthetic-00167", "synthetic-00167"},
			{"/strict/api/v1/en/search?q=corpuspotato&limit=20", "synthetic-00000"},
			{"/demo/ssr?view=terminal", "Rendered on request"},
		}
	}
	var r []route
	for i := 0; i < 334; i++ {
		for _, l := range []string{"ar", "bn", "en"} {
			r = append(r, route{fmt.Sprintf("/strict/%s/blog/synthetic-%05d?view=lightweight", l, i), fmt.Sprintf("identifier%05d", i)})
		}
	}
	return r
}

type result struct {
	Successes, Errors, WireBytes                                       uint64
	DurationSeconds, SuccessRPS, P50MS, P95MS, P99MS, ClientCPUSeconds float64
	Error                                                              string
	Histogram                                                          [bins]uint64 `json:"-"`
}

func percentile(h *[bins]uint64, n uint64, p uint64) float64 {
	if n == 0 {
		return 0
	}
	rank := (n*p + 99) / 100
	var sum uint64
	for i, v := range h {
		sum += v
		if sum >= rank {
			return float64(time.Duration(i+1)*binWidth) / float64(time.Millisecond)
		}
	}
	return float64(time.Duration(bins)*binWidth) / float64(time.Millisecond)
}
func cpu() float64 {
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) != nil {
		return 0
	}
	return float64(r.Utime.Sec+r.Stime.Sec) + float64(r.Utime.Usec+r.Stime.Usec)/1e6
}
func run(port, workers int, duration time.Duration, mode string, closeConn bool) result {
	rs := routes(mode)
	client := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	tr := &http.Transport{Proxy: nil, DisableCompression: true, DisableKeepAlives: closeConn, MaxIdleConns: workers, MaxIdleConnsPerHost: workers, MaxConnsPerHost: workers, IdleConnTimeout: 10 * time.Second, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}
	client.Transport = tr
	defer tr.CloseIdleConnections()
	origin := "http://127.0.0.1:" + strconv.Itoa(port)
	rows := make([]result, workers)
	var failed atomic.Bool
	var wg sync.WaitGroup
	start := time.Now()
	initialCPU := cpu()
	deadline := start.Add(duration)
	for i := 0; i < workers; i++ {
		wg.Go(func() {
			row := &rows[i]
			var buf bytes.Buffer
			for count := 0; time.Now().Before(deadline) && !failed.Load(); count++ {
				// Stagger the broad working set across all 1002 article representations.
				route := rs[(i*len(rs)/workers+count)%len(rs)]
				req, err := http.NewRequest("GET", origin+route.path, nil)
				if err == nil {
					req.Header.Set("Accept-Encoding", "identity")
					req.Header.Set("User-Agent", "POTATOTEST++/turbo")
					begin := time.Now()
					var response *http.Response
					response, err = client.Do(req)
					if err == nil {
						buf.Reset()
						_, err = io.Copy(&buf, io.LimitReader(response.Body, maxBody+1))
						closeErr := response.Body.Close()
						elapsed := time.Since(begin)
						if err == nil {
							err = closeErr
						}
						if err == nil && (response.StatusCode != 200 || buf.Len() > maxBody || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Set-Cookie") != "" || !bytes.Contains(buf.Bytes(), []byte(route.marker))) {
							err = fmt.Errorf("invalid response for %s: %d", route.path, response.StatusCode)
						}
						if err == nil {
							row.Successes++
							row.WireBytes += uint64(buf.Len())
							row.Histogram[min(bins-1, int(elapsed/binWidth))]++
						}
					}
				}
				if err != nil {
					row.Errors++
					row.Error = err.Error()
					failed.Store(true)
					return
				}
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	out := result{DurationSeconds: elapsed, ClientCPUSeconds: cpu() - initialCPU}
	for _, r := range rows {
		out.Successes += r.Successes
		out.Errors += r.Errors
		out.WireBytes += r.WireBytes
		if out.Error == "" {
			out.Error = r.Error
		}
		for i, v := range r.Histogram {
			out.Histogram[i] += v
		}
	}
	out.SuccessRPS = float64(out.Successes) / elapsed
	out.P50MS = percentile(&out.Histogram, out.Successes, 50)
	out.P95MS = percentile(&out.Histogram, out.Successes, 95)
	out.P99MS = percentile(&out.Histogram, out.Successes, 99)
	return out
}
func main() {
	port := flag.Int("port", 0, "local listener port")
	workers := flag.Int("workers", 8, "concurrent clients (1..64)")
	seconds := flag.Int("seconds", 3, "load duration (1..60 seconds)")
	mode := flag.String("mode", "mixed", "mixed or articles (1002 distinct representations)")
	closeConn := flag.Bool("new-connection", false, "disable keepalive")
	flag.Parse()
	if flag.NArg() != 0 || *port < 1 || *port > 65535 || *workers < 1 || *workers > 64 || *seconds < 1 || *seconds > 60 || (*mode != "mixed" && *mode != "articles") {
		fmt.Fprintln(os.Stderr, "invalid options")
		os.Exit(2)
	}
	r := run(*port, *workers, time.Duration(*seconds)*time.Second, *mode, *closeConn)
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		os.Exit(1)
	}
	if r.Errors > 0 || r.Successes == 0 {
		os.Exit(1)
	}
}
