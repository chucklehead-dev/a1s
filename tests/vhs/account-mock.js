// Minimal account-service endpoint for demo recordings.
//
// The testworld aws-mock deliberately models only the services the Bombadil
// suites exercise; region-scope creation additionally calls
// account:ListRegions, which the demo's scope tape needs. This sidecar serves
// that one restJson1 operation (POST /listRegions) with a fixed, photogenic
// region list so the region picker fills instantly. Wire keys ("Regions",
// "RegionName", "RegionOptStatus", "NextToken") mirror the generated
// aws-sdk-go-v2 service/account deserializer; the request's
// RegionOptStatusContains filter is ignored because every served region is
// enabled anyway.
//
// Usage: node account-mock.js <port-file>
"use strict";

const http = require("http");
const fs = require("fs");

const portFile = process.argv[2];
if (!portFile) {
  console.error("usage: node account-mock.js <port-file>");
  process.exit(2);
}

const regions = [
  "us-east-1",
  "us-east-2",
  "us-west-2",
  "ca-central-1",
  "eu-west-1",
  "eu-central-1",
  "ap-northeast-1",
  "ap-southeast-2",
].map((name) => ({ RegionName: name, RegionOptStatus: "ENABLED_BY_DEFAULT" }));

const server = http.createServer((req, res) => {
  let body = "";
  req.on("data", (chunk) => (body += chunk));
  req.on("end", () => {
    if (req.method === "POST" && req.url.split("?")[0] === "/listRegions") {
      res.setHeader("Content-Type", "application/json");
      res.end(JSON.stringify({ Regions: regions }));
      return;
    }
    res.statusCode = 400;
    res.setHeader("Content-Type", "application/json");
    res.setHeader("X-Amzn-ErrorType", "UnknownOperationException");
    res.end(
      JSON.stringify({ message: "operation is not modeled by the demo account endpoint" }),
    );
  });
});

server.listen(0, "127.0.0.1", () => {
  const port = server.address().port;
  fs.writeFileSync(
    portFile,
    JSON.stringify({ baseUrl: `http://127.0.0.1:${port}`, host: "127.0.0.1", port }) + "\n",
  );
});
