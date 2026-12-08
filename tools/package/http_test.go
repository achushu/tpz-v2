package main

import (
	"io"
	"net/http"
	"time"
)

// httpGet fetches a page from the packaged server, retrying while it starts.
func httpGet(url string) (string, error) {
	var last error
	for i := 0; i < 50; i++ {
		resp, err := http.Get(url)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return string(b), nil
		}
		last = err
		time.Sleep(100 * time.Millisecond)
	}
	return "", last
}
