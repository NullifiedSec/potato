const sass = require("sass");
if (process.argv.length !== 3) throw new Error("expected one trusted stylesheet path");
const result = sass.compile(process.argv[2], {style: "compressed", charset: false, sourceMap: false});
process.stdout.write(result.css);
