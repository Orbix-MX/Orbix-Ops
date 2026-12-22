const fs = require("node:fs")
const version = process.env.APP_VERSION || "1.0.0"
fs.writeFileSync("version.json", JSON.stringify({ service: "orbix-node-agent", version }))
