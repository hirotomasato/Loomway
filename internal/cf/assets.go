package cf

import _ "embed"

//go:embed templates/edgetunnel_worker.js
var workerTemplate []byte
