package httpapi

import (
	"net/http"

	"eventkit/internal/webui"
)

func assets() http.Handler {
	return webui.Handler()
}
