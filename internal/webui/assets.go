package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static/*
var static embed.FS

func Handler() http.Handler {
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(files))
}
