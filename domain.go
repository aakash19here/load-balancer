package main

import (
	"net/http/httputil"
	"net/url"
	"sync"
)

type Backend struct {
	Alive        bool
	URL          *url.URL
	mux          sync.RWMutex
	ReverseProxy *httputil.ReverseProxy
}

type ServerPool struct {
	current  uint64
	backends []*Backend
}
