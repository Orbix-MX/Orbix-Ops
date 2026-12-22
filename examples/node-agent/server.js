const http = require("node:http")
const version = require("./version.json")

http.createServer((req, res) => {
  if (req.url !== "/health" && req.url !== "/version") {
    res.writeHead(404).end()
    return
  }
  res.setHeader("Content-Type", "application/json")
  res.end(JSON.stringify(req.url === "/health" ? { ok: true } : version))
}).listen(Number(process.env.PORT || 3000), "127.0.0.1")
