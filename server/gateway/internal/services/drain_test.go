package services

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDrainWaitsForConsumerRequest(t *testing.T) {
	main := httptest.NewServer(http.NotFoundHandler())
	defer main.Close()
	started, release := make(chan struct{}), make(chan struct{})
	consumer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	defer consumer.Close()
	result := make(chan int, 1)
	go func() {
		req, err := http.NewRequestWithContext(t.Context(), "POST", consumer.URL, nil)
		if err == nil {
			res, err := consumer.Client().Do(req)
			if err == nil {
				if err := res.Body.Close(); err != nil {
					t.Error(err)
				}
				result <- res.StatusCode
				return
			}
		}
		result <- 0
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("request did not start")
	}
	done := make(chan struct{})
	stopping := make(chan struct{})
	consumer.Config.RegisterOnShutdown(func() { close(stopping) })
	go func() {
		drain(t.Context(), main.Config, consumer.Config)
		close(done)
	}()
	select {
	case <-done:
		close(release)
		t.Fatal("returned before the active request finished")
	case <-stopping:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("consumer shutdown did not start")
	}
	close(release)
	<-done
	if got := <-result; got != http.StatusNoContent {
		t.Fatalf("consumer request returned %d", got)
	}
}
