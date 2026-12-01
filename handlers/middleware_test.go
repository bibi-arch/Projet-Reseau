/**
 * @file middleware_test.go
 * @author Bibiane Gagné-Caron
 * @brief Tests des middlewares et du timeout d'une requête.
 */

package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// TestRecover vérifie qu'une panique dans un handler donne une erreur 500.
//
// Paramètres :
//   - t : le test en cours
func TestRecover(t *testing.T) {
	panicking := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	rec := httptest.NewRecorder()
	Recover(panicking).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusInternalServerError || body["error"] != "Internal server error" {
		t.Fatalf("expected 500 Internal server error, got %d %v", rec.Code, body)
	}
}

// TestTimeoutMiddleware vérifie que le middleware Timeout met un délai d'environ 2 s.
//
// Paramètres :
//   - t : le test en cours
func TestTimeoutMiddleware(t *testing.T) {
	var deadline time.Time
	var ok bool
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadline, ok = r.Context().Deadline()
	})
	start := time.Now()
	Timeout(2*time.Second)(inner).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if !ok {
		t.Fatal("context has no deadline")
	}
	if d := deadline.Sub(start); d < 1900*time.Millisecond || d > 2100*time.Millisecond {
		t.Fatalf("expected a deadline about 2s away, got %v", d)
	}
}

// TestRequestIDUnique vérifie que 200 requêtes simultanées ont toutes un identifiant différent.
//
// Paramètres :
//   - t : le test en cours
func TestRequestIDUnique(t *testing.T) {
	var mu sync.Mutex // protège seen, rempli par les handlers concurrents
	seen := make(map[string]bool)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := RequestIDFrom(r.Context())
		mu.Lock()
		defer mu.Unlock()
		if id == "" || seen[id] {
			t.Errorf("request ID %q is empty or duplicated", id)
		}
		seen[id] = true
	})
	handler := RequestID(inner)

	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() {
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		})
	}
	wg.Wait()
	if len(seen) != 200 {
		t.Fatalf("expected 200 IDs, got %d", len(seen))
	}
}

// TestRequestTimeout bloque le worker écrivain et vérifie que la requête répond 503 après le délai, sans que son job soit exécuté.
//
// Paramètres :
//   - t : le test en cours
func TestRequestTimeout(t *testing.T) {
	s := newTestServer(t, 100*time.Millisecond)
	id := s.newDeck(t, "")

	// Occupe l'unique worker écrivain jusqu'à la fin du test.
	release := make(chan struct{})
	blocked := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		s.pool.Write(context.Background(), "block", func(ctx context.Context, tx *sql.Tx) (any, error) {
			close(blocked)
			<-release
			return nil, nil
		})
	})
	<-blocked

	start := time.Now()
	status, body := s.get(t, "/api/deck/"+id+"/draw/")
	elapsed := time.Since(start)
	close(release)
	wg.Wait()

	if status != http.StatusServiceUnavailable || body["error"] != "Request timeout" {
		t.Fatalf("expected 503 Request timeout, got %d %v", status, body)
	}
	if elapsed > time.Second {
		t.Fatalf("handler waited %v instead of giving up after the timeout", elapsed)
	}

	// Le job expiré n'a pas été exécuté : la carte est toujours dans le deck.
	if r := s.getOK(t, "/api/deck/"+id+"/draw/"); r.Remaining != 51 || r.Cards[0].Code != "AS" {
		t.Fatalf("expired job must not run, got %+v", r)
	}
}
