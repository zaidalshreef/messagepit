package main

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"sync/atomic"
)

func main() {
	target, err := url.Parse(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	var failed atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("synthetic_fail_once") == "1" && failed.CompareAndSwap(false, true) {
			log.Print("injected synthetic pre-capture 503")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		proxy.ServeHTTP(w, r)
	})
	server := &http.Server{Addr: os.Args[1], Handler: handler}
	log.Fatal(server.ListenAndServeTLS(os.Args[3], os.Args[4]))
}
