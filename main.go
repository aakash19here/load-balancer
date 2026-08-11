package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const (
	Attempts int = iota
	Retry
)

func (s *ServerPool) NextIndex() int {
	// modulo makes sure the the index doesn't go beyond the length of the backend
	// [A, B ,C] -> 0, 1, 2
	// 0 % 3 = 0 , 1 % 3 -> 1, 2 % 3 -> 2 .
	return int(atomic.AddUint64(&s.current, uint64(1)) % uint64(len(s.backends)))
}

func (b *Backend) IsAlive() bool {
	b.mux.RLock()
	defer b.mux.RUnlock()

	return b.Alive
}

var serverPool ServerPool

func (b *Backend) SetAlive(alive bool) {
	b.mux.Lock()
	defer b.mux.Unlock()

	b.Alive = alive
}

func (s *ServerPool) MarkBackendStatus(url *url.URL, alive bool) {
	for _, backend := range s.backends {
		if backend.URL.String() == url.String() {
			backend.SetAlive(alive)
			break
		}
	}
}

func lb(w http.ResponseWriter, r *http.Request) {
	peer := serverPool.GetNextPeer()

	if peer != nil {
		peer.ReverseProxy.ServeHTTP(w, r)
		return
	}

	http.Error(w, "Service not available", http.StatusServiceUnavailable)

}

func (s *ServerPool) GetNextPeer() *Backend {
	next := s.NextIndex()

	l := len(s.backends) + next

	for i := next; i < l; i++ {
		idx := i % len(s.backends)

		if s.backends[idx].IsAlive() {
			if i != next {
				atomic.StoreUint64(&s.current, uint64(idx)) // mark the current one
			}
			return s.backends[idx]
		}
	}

	return nil
}

func (s *ServerPool) AddBackend(b *Backend) {
	s.backends = append(s.backends, b)
}

func GetAttemptsFromContext(r *http.Request) int {
	if attemps, ok := r.Context().Value(Attempts).(int); ok {
		return attemps
	}

	return 1
}

func GetRetriesFromContext(r *http.Request) int {
	if retry, ok := r.Context().Value(Retry).(int); ok {
		return retry
	}

	return 1
}

func isBackendAlive(u *url.URL) bool {
	timeout := 2 * time.Second

	conn, err := net.DialTimeout("tcp", u.Host, timeout)

	if err != nil {
		log.Println("Site unreachable, error: ", err)
		return false
	}

	defer conn.Close()

	return true
}

func (s *ServerPool) HealthCheck() {
	for _, b := range s.backends {
		status := "up"

		alive := isBackendAlive(b.URL)

		b.SetAlive(alive)

		if !alive {
			status = "down"
		}

		log.Printf("%s [%s]\n", b.URL, status)
	}
}

func healthCheck() {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		log.Println("Starting health check...")
		serverPool.HealthCheck()
		log.Println("Health check completed")
	}
}

func main() {
	var serverList string
	var port int
	flag.StringVar(&serverList, "backends", "", "Load balanced backends, use commas to separate")
	flag.IntVar(&port, "port", 3030, "Port to serve")
	flag.Parse()

	if len(serverList) == 0 {
		log.Fatal("Please provide one or more backends to load balance")
	}

	tokens := strings.Split(serverList, ",")

	for _, tok := range tokens {
		serverUrl, err := url.Parse(tok)

		if err != nil {
			log.Fatal(err)
		}

		proxy := httputil.NewSingleHostReverseProxy(serverUrl)

		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("[%s] %s\n", serverUrl.Host, err.Error())

			retries := GetRetriesFromContext(r)

			if retries < 3 {
				timer := time.NewTimer(10 * time.Millisecond)
				defer timer.Stop()

				select {
				case <-timer.C:
				case <-r.Context().Done():
					return
				}

				ctx := context.WithValue(r.Context(), Retry, retries+1)
				proxy.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			serverPool.MarkBackendStatus(serverUrl, false)
			attempts := GetAttemptsFromContext(r)

			log.Printf("%s(%s) Attempting retry %d\n", r.RemoteAddr, r.URL.Path, attempts)
			ctx := context.WithValue(r.Context(), Attempts, attempts+1)
			lb(w, r.WithContext(ctx))
		}

		serverPool.AddBackend(&Backend{
			Alive:        true,
			URL:          serverUrl,
			ReverseProxy: proxy,
		})

		log.Printf("Configured server: %s\n", serverUrl)

	}

	server := http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: http.HandlerFunc(lb),
	}

	go healthCheck()

	log.Printf("Load Balancer started at :%d\n", port)

	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}

}
