/**
 * @file handlers_test.go
 * @author Bibiane Gagné-Caron
 * @brief Tests des endpoints avec httptest, test de charge et historique.
 */

package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"Projet_Reseau/database"
	"Projet_Reseau/models"
	"Projet_Reseau/utils"
)

const testBaseURL = "http://localhost:8080"

type testServer struct {
	h      *Handler
	routes http.Handler
	pool   *database.WorkerPool
	db     *sql.DB
}

// newTestServer crée le serveur complet sur une base temporaire.
//
// À la fin du test, tout est arrêté dans l'ordre : historique, pool, base.
//
// Paramètres :
//   - t : le test en cours
//   - timeout : délai par requête (0 pour la valeur par défaut)
//
// Retour : le serveur de test.
func newTestServer(t *testing.T, timeout time.Duration) *testServer {
	t.Helper()
	db, err := database.InitDB(filepath.Join(t.TempDir(), "test.db"), 3)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := database.NewWorkerPool(db, 3)
	if err != nil {
		t.Fatal(err)
	}
	h := New(pool, database.NewDeckCache(), Config{BaseURL: testBaseURL, Timeout: timeout, StaticDir: "../static/img/SVG"})
	t.Cleanup(func() {
		h.Wait()
		pool.Close()
		db.Close()
	})
	return &testServer{h: h, routes: h.Routes(), pool: pool, db: db}
}

// get envoie une requête GET au routeur et décode la réponse JSON.
//
// Paramètres :
//   - t : le test en cours
//   - path : chemin de la requête
//
// Retour : le code HTTP et le JSON décodé.
func (s *testServer) get(t *testing.T, path string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: invalid JSON %q: %v", path, rec.Body.String(), err)
	}
	return rec.Code, body
}

// getOK envoie une requête GET qui doit réussir et décode la réponse.
//
// Paramètres :
//   - t : le test en cours
//   - path : chemin de la requête
//
// Retour : la réponse décodée.
func (s *testServer) getOK(t *testing.T, path string) models.Response {
	t.Helper()
	rec := httptest.NewRecorder()
	s.routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, body %s", path, rec.Code, rec.Body.String())
	}
	var resp models.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

// newDeck crée un deck avec /api/deck/new/.
//
// Paramètres :
//   - t : le test en cours
//   - query : paramètres à ajouter (ex. "?deck_count=6")
//
// Retour : le deck_id du deck créé.
func (s *testServer) newDeck(t *testing.T, query string) string {
	t.Helper()
	return s.getOK(t, "/api/deck/new/"+query).DeckID
}

// codes extrait les codes d'une liste de cartes.
//
// Paramètres :
//   - cards : les cartes
//
// Retour : les codes.
func codes(cards []models.Card) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = c.Code
	}
	return out
}

// TestNewDeck vérifie la création des différents types de decks.
//
// Paramètres :
//   - t : le test en cours
func TestNewDeck(t *testing.T) {
	s := newTestServer(t, 0)
	cases := []struct {
		name      string
		path      string
		shuffled  bool
		remaining int
	}{
		{"standard", "/api/deck/new/", false, 52},
		{"mélangé", "/api/deck/new/shuffle/", true, 52},
		{"6 paquets", "/api/deck/new/shuffle/?deck_count=6", true, 312},
		{"jokers", "/api/deck/new/?jokers_enabled=true", false, 54},
		{"partiel", "/api/deck/new/shuffle/?cards=AS,2S,KS,AD,2D,KD,AC,2C,KC,AH,2H,KH", true, 12},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, body := s.get(t, c.path)
			if body["success"] != true || body["shuffled"] != c.shuffled || body["remaining"] != float64(c.remaining) {
				t.Fatalf("unexpected response %v", body)
			}
			if id, _ := body["deck_id"].(string); len(id) != 12 {
				t.Fatalf("invalid deck_id %q", id)
			}
			// L'API originale ne renvoie ni cartes ni piles à la création.
			if _, ok := body["cards"]; ok {
				t.Fatalf("unexpected cards field: %v", body)
			}
		})
	}
}

// TestDrawUnshuffledOrder vérifie qu'un deck non mélangé donne AS, 2S, 3S et que la réponse a le bon format.
//
// Paramètres :
//   - t : le test en cours
func TestDrawUnshuffledOrder(t *testing.T) {
	s := newTestServer(t, 0)
	id := s.newDeck(t, "")

	resp := s.getOK(t, "/api/deck/"+id+"/draw/?count=3")
	if want := []string{"AS", "2S", "3S"}; !slices.Equal(codes(resp.Cards), want) {
		t.Fatalf("expected %v, got %v", want, codes(resp.Cards))
	}
	if resp.Remaining != 49 || resp.Shuffled != nil {
		t.Fatalf("unexpected response %+v", resp)
	}
	want := models.Card{Code: "AS", Image: testBaseURL + "/static/img/AS.svg", Value: "AS", Suit: "PIQUE"}
	if resp.Cards[0] != want {
		t.Fatalf("expected %+v, got %+v", want, resp.Cards[0])
	}
}

// TestNewDeckDraw vérifie /api/deck/new/draw/ et que le deck créé est utilisable ensuite.
//
// Paramètres :
//   - t : le test en cours
func TestNewDeckDraw(t *testing.T) {
	s := newTestServer(t, 0)
	resp := s.getOK(t, "/api/deck/new/draw/?count=2")
	if len(resp.Cards) != 2 || resp.Remaining != 50 {
		t.Fatalf("unexpected response %+v", resp)
	}
	// Le deck créé est utilisable ensuite.
	if next := s.getOK(t, "/api/deck/"+resp.DeckID+"/draw/"); next.Remaining != 49 {
		t.Fatalf("expected 49 remaining, got %d", next.Remaining)
	}
}

// TestPileFlow teste toutes les opérations de piles l'une après l'autre.
//
// Paramètres :
//   - t : le test en cours
func TestPileFlow(t *testing.T) {
	s := newTestServer(t, 0)
	id := s.newDeck(t, "")
	base := "/api/deck/" + id
	s.getOK(t, base+"/draw/?count=5") // AS 2S 3S 4S 5S

	add := s.getOK(t, base+"/pile/discard/add/?cards=AS,2S,3S")
	if add.Remaining != 47 || add.Piles["discard"].Remaining != 3 {
		t.Fatalf("add: %+v", add)
	}
	s.getOK(t, base+"/pile/player1/add/?cards=4S")

	list := s.getOK(t, base+"/pile/discard/list/")
	if got := codes(list.Piles["discard"].Cards); !slices.Equal(got, []string{"AS", "2S", "3S"}) {
		t.Fatalf("list: expected AS 2S 3S, got %v", got)
	}
	if p1 := list.Piles["player1"]; p1.Remaining != 1 || p1.Cards != nil {
		t.Fatalf("list: other piles show only their count, got %+v", p1)
	}

	top := s.getOK(t, base+"/pile/discard/draw/")
	if got := codes(top.Cards); !slices.Equal(got, []string{"3S"}) {
		t.Fatalf("draw top: expected 3S, got %v", got)
	}
	bottom := s.getOK(t, base+"/pile/discard/draw/bottom/")
	if got := codes(bottom.Cards); !slices.Equal(got, []string{"AS"}) {
		t.Fatalf("draw bottom: expected AS, got %v", got)
	}
	if bottom.Piles["discard"].Remaining != 1 {
		t.Fatalf("draw bottom: expected 1 card left, got %+v", bottom.Piles)
	}

	s.getOK(t, base+"/pile/discard/add/?cards=AS,3S,5S")
	if r := s.getOK(t, base+"/pile/discard/draw/random/?count=2"); len(r.Cards) != 2 {
		t.Fatalf("draw random: %+v", r)
	}
	if r := s.getOK(t, base+"/pile/discard/shuffle/"); r.Piles["discard"].Remaining != 2 {
		t.Fatalf("shuffle: %+v", r)
	}

	ret := s.getOK(t, base+"/pile/discard/return/")
	if ret.Piles["discard"].Remaining != 0 || ret.Remaining != 49 || ret.Shuffled == nil {
		t.Fatalf("pile return: %+v", ret)
	}
	// Retour de toutes les cartes en main ; la carte de player1 reste dans sa pile.
	if r := s.getOK(t, base+"/return/"); r.Remaining != 51 {
		t.Fatalf("return: expected 51, got %d", r.Remaining)
	}
	// Mélange complet : la pile de player1 revient aussi dans le deck.
	if r := s.getOK(t, base+"/shuffle/"); r.Remaining != 52 || r.Shuffled == nil || !*r.Shuffled {
		t.Fatalf("shuffle: %+v", r)
	}
}

// TestMoveCardBetweenPiles vérifie qu'une carte ajoutée à une autre pile est déplacée.
//
// Paramètres :
//   - t : le test en cours
func TestMoveCardBetweenPiles(t *testing.T) {
	s := newTestServer(t, 0)
	base := "/api/deck/" + s.newDeck(t, "")
	s.getOK(t, base+"/draw/")
	s.getOK(t, base+"/pile/a/add/?cards=AS")
	resp := s.getOK(t, base+"/pile/b/add/?cards=AS")
	if resp.Piles["a"].Remaining != 0 || resp.Piles["b"].Remaining != 1 {
		t.Fatalf("expected AS to move from a to b, got %+v", resp.Piles)
	}
}

// TestShuffleRemaining vérifie que shuffle avec remaining=true ne touche pas aux cartes pigées ni aux piles.
//
// Paramètres :
//   - t : le test en cours
func TestShuffleRemaining(t *testing.T) {
	s := newTestServer(t, 0)
	base := "/api/deck/" + s.newDeck(t, "")
	s.getOK(t, base+"/draw/?count=2")
	s.getOK(t, base+"/pile/hand/add/?cards=AS")

	resp := s.getOK(t, base+"/shuffle/?remaining=true")
	if resp.Remaining != 50 {
		t.Fatalf("expected 50 (drawn cards untouched), got %d", resp.Remaining)
	}
	list := s.getOK(t, base+"/pile/hand/list/")
	if list.Piles["hand"].Remaining != 1 {
		t.Fatalf("pile must be untouched, got %+v", list.Piles)
	}
}

// TestImages vérifie que seules les images SVG sont servies.
//
// Paramètres :
//   - t : le test en cours
func TestImages(t *testing.T) {
	s := newTestServer(t, 0)
	cases := []struct {
		path   string
		status int
	}{
		{"/static/img/AS.svg", http.StatusOK},
		{"/static/img/10H.svg", http.StatusOK},
		{"/static/img/back.svg", http.StatusOK},
		{"/static/img/X1.svg", http.StatusOK},
		{"/static/img/AS.png", http.StatusNotFound},
		{"/static/img/ZZ.svg", http.StatusNotFound},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
			if rec.Code != c.status {
				t.Fatalf("expected %d, got %d", c.status, rec.Code)
			}
			if c.status == http.StatusOK && rec.Header().Get("Content-Type") != "image/svg+xml" {
				t.Fatalf("unexpected content type %q", rec.Header().Get("Content-Type"))
			}
		})
	}
}

// fetch envoie une vraie requête HTTP et décode la réponse.
//
// Paramètres :
//   - client : le client HTTP
//   - url : l'URL complète
//
// Retour : la réponse décodée, ou une erreur si le code n'est pas 200.
func fetch(client *http.Client, url string) (models.Response, error) {
	res, err := client.Get(url)
	if err != nil {
		return models.Response{}, err
	}
	defer res.Body.Close()
	var resp models.Response
	if err := json.NewDecoder(res.Body).Decode(&resp); err != nil {
		return resp, err
	}
	if res.StatusCode != http.StatusOK {
		return resp, fmt.Errorf("status %d", res.StatusCode)
	}
	return resp, nil
}

// loadClient crée un client HTTP limité à 64 connexions pour les tests de charge.
//
// Sans cette limite, le test échoue sous Windows.
//
// Retour : le client.
func loadClient() *http.Client {
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{MaxConnsPerHost: 64, MaxIdleConnsPerHost: 64},
	}
}

// drawHTTP lance n requêtes draw/?count=1 en même temps.
//
// Paramètres :
//   - srv : le serveur de test
//   - deckID : identifiant du deck
//   - n : nombre de requêtes
//
// Retour : les codes des cartes reçues, et la première erreur s'il y en a une.
func drawHTTP(srv *httptest.Server, deckID string, n int) ([]string, error) {
	client := loadClient()
	defer client.CloseIdleConnections()
	var mu sync.Mutex // protège got
	var got []string
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			resp, err := fetch(client, srv.URL+"/api/deck/"+deckID+"/draw/?count=1")
			if err != nil {
				errs <- err
				return
			}
			mu.Lock()
			got = append(got, codes(resp.Cards)...)
			mu.Unlock()
		})
	}
	wg.Wait()
	close(errs)
	return got, <-errs
}

// TestConcurrentDraw52HTTP envoie 52 requêtes simultanées sur un deck non mélangé et vérifie qu'on reçoit les 52 cartes, chacune une seule fois.
//
// Paramètres :
//   - t : le test en cours
func TestConcurrentDraw52HTTP(t *testing.T) {
	s := newTestServer(t, 0)
	srv := httptest.NewServer(s.routes)
	defer srv.Close()
	id := s.newDeck(t, "")

	got, err := drawHTTP(srv, id, 52)
	if err != nil {
		t.Fatal(err)
	}
	want := utils.NewOrder(1, false)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("expected each of the 52 cards once, got %d cards", len(got))
	}
}

// TestLoadSameDeck est un test de charge : 300 requêtes simultanées sur le même deck, avec mesure des requêtes par seconde.
//
// Paramètres :
//   - t : le test en cours
func TestLoadSameDeck(t *testing.T) {
	s := newTestServer(t, 5*time.Second)
	srv := httptest.NewServer(s.routes)
	defer srv.Close()
	id := s.newDeck(t, "?deck_count=6")
	const requests = 300

	start := time.Now()
	got, err := drawHTTP(srv, id, requests)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d requêtes simultanées en %v : %.0f req/s", requests, elapsed, requests/elapsed.Seconds())

	// Intégrité : exactement les 300 cartes du dessus, aucune perdue ni dupliquée.
	want := utils.NewOrder(6, false)[:requests]
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("drawn cards do not match the top %d cards", requests)
	}
	if r := s.getOK(t, "/api/deck/"+id+"/draw/?count=12"); r.Remaining != 0 {
		t.Fatalf("expected 0 remaining, got %d", r.Remaining)
	}
}

// TestIsolationHTTP vérifie que plusieurs decks pigés en même temps ne se mélangent pas.
//
// Paramètres :
//   - t : le test en cours
func TestIsolationHTTP(t *testing.T) {
	s := newTestServer(t, 5*time.Second)
	srv := httptest.NewServer(s.routes)
	defer srv.Close()

	const decks = 4
	ids := make([]string, decks)
	for i := range ids {
		ids[i] = s.newDeck(t, "")
	}
	results := make([][]string, decks)
	errs := make([]error, decks)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() { results[i], errs[i] = drawHTTP(srv, id, 52) })
	}
	wg.Wait()

	want := utils.NewOrder(1, false)
	slices.Sort(want)
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("deck %d: %v", i, errs[i])
		}
		slices.Sort(results[i])
		if !slices.Equal(results[i], want) {
			t.Errorf("deck %d: expected its own 52 cards, got %d", i, len(results[i]))
		}
	}
}

// TestHistory vérifie que l'historique est écrit après la réponse avec l'identifiant de chaque requête.
//
// Paramètres :
//   - t : le test en cours
func TestHistory(t *testing.T) {
	s := newTestServer(t, 0)
	id := s.newDeck(t, "")
	s.getOK(t, "/api/deck/"+id+"/draw/")
	s.getOK(t, "/api/deck/"+id+"/pile/x/add/?cards=AS")
	s.getOK(t, "/api/deck/"+id+"/pile/x/list/") // lecture : pas d'historique
	s.h.Wait()

	rows, err := s.db.QueryContext(context.Background(), "SELECT request_id, operation FROM historique WHERE deck_id = ? ORDER BY timestamp, id", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ops []string
	requestIDs := make(map[string]bool)
	for rows.Next() {
		var reqID, op string
		if err := rows.Scan(&reqID, &op); err != nil {
			t.Fatal(err)
		}
		ops = append(ops, op)
		requestIDs[reqID] = true
	}
	if want := []string{models.OpNewDeck, models.OpDraw, models.OpPileAdd}; !slices.Equal(ops, want) {
		t.Fatalf("expected %v, got %v", want, ops)
	}
	if len(requestIDs) != 3 || requestIDs[""] {
		t.Fatalf("expected 3 distinct request IDs, got %v", requestIDs)
	}
}
