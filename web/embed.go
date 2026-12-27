// Package web contains the sorter's user interface.
package web

import "embed"

//go:embed index.html app.css app.js
var Files embed.FS
