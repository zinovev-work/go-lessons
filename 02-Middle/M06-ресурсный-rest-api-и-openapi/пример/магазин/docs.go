package main

import (
	"net/http/httputil"
	"net/url"
)

func docsProxy() *httputil.ReverseProxy {
	target := &url.URL{Scheme: "http", Host: "docs:8080"}
	return httputil.NewSingleHostReverseProxy(target)
}
