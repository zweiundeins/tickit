package main

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A page with many images: a browser asks for up to 100 files at once over
// HTTP/2, all from one address, and none gets 429.
func TestInFlightPerAddress(t *testing.T) {
	const n = 100
	var arrived sync.WaitGroup
	arrived.Add(n)
	all := make(chan struct{})
	go func() { arrived.Wait(); close(all) }()
	h := inFlight(200).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived.Done()
		select { // every request is open at once
		case <-all:
		case <-time.After(10 * time.Second):
		}
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 0, MaxIdleConnsPerHost: n}}
	codes := make(chan int, n)
	for range n {
		go func() {
			req, _ := http.NewRequest("GET", srv.URL+"/static/img.png", nil)
			req.Header.Set("X-Forwarded-For", "203.0.113.7") // one client behind the proxy
			res, err := client.Do(req)
			if err != nil {
				codes <- 0
				return
			}
			res.Body.Close()
			codes <- res.StatusCode
		}()
	}
	for range n {
		if code := <-codes; code != http.StatusOK {
			t.Errorf("a request answered %d", code)
		}
	}
	select {
	case <-all:
	default:
		t.Error("the requests were not open at once")
	}
}
