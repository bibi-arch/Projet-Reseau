/**
 * @file erreurs_test.go
 * @author Bibiane Gagné-Caron
 * @brief Tests des erreurs de l'API (code HTTP et message).
 */

package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestErrors vérifie le code HTTP et le message exact de chaque erreur de l'API.
//
// Paramètres :
//   - t : le test en cours
func TestErrors(t *testing.T) {
	s := newTestServer(t, 0)
	single := s.newDeck(t, "")
	multi := s.newDeck(t, "?deck_count=2")
	partial := s.newDeck(t, "?cards=AS")
	empty := s.newDeck(t, "?cards=KH")
	s.getOK(t, "/api/deck/"+empty+"/draw/")

	// Une pile qui existe mais qui est vide.
	s.getOK(t, "/api/deck/"+single+"/draw/")
	s.getOK(t, "/api/deck/"+single+"/pile/vide/add/?cards=AS")
	s.getOK(t, "/api/deck/"+single+"/pile/vide/draw/")

	d := "/api/deck/" + single
	cases := []struct {
		name    string
		path    string
		status  int
		message string
	}{
		{"deck inexistant", "/api/deck/inconnu/draw/", http.StatusNotFound, "Deck not found"},
		{"deck inexistant, pile", "/api/deck/inconnu/pile/p/list/", http.StatusNotFound, "Deck not found"},
		{"pas assez de cartes", d + "/draw/?count=60", http.StatusBadRequest, "Not enough cards remaining"},
		{"deck vide", "/api/deck/" + empty + "/draw/", http.StatusBadRequest, "Deck is empty"},
		{"carte invalide", "/api/deck/new/?cards=99Z", http.StatusBadRequest, "Invalid card code"},
		{"carte invalide, pile", d + "/pile/p/add/?cards=1X", http.StatusBadRequest, "Invalid card code"},
		{"cartes dupliquées", d + "/pile/p/add/?cards=AS,as", http.StatusBadRequest, "Duplicate cards in request"},
		{"carte absente du deck", "/api/deck/" + partial + "/return/?cards=KH", http.StatusNotFound, "Card not found in deck"},
		{"carte absente de la pile", d + "/pile/vide/return/?cards=KH", http.StatusNotFound, "Card not found in pile"},
		{"carte absente de la pile, pige", d + "/pile/vide/draw/?cards=KH", http.StatusBadRequest, "Pile is empty"},
		{"pile inexistante", d + "/pile/inconnue/list/", http.StatusNotFound, "Pile not found"},
		{"pile vide", d + "/pile/vide/draw/", http.StatusBadRequest, "Pile is empty"},
		{"pile sur deck multiple", "/api/deck/" + multi + "/pile/p/add/?cards=AS", http.StatusBadRequest, "Pile operations not supported with multiple decks"},
		{"carte non pigée", d + "/pile/p/add/?cards=KD", http.StatusBadRequest, "Invalid parameter"},
		{"cards manquant", d + "/pile/p/add/", http.StatusBadRequest, "Invalid parameter"},
		{"count non entier", d + "/draw/?count=abc", http.StatusBadRequest, "Invalid parameter"},
		{"booléen invalide", "/api/deck/new/?jokers_enabled=peut-etre", http.StatusBadRequest, "Invalid parameter"},
		{"count à zéro", d + "/draw/?count=0", http.StatusBadRequest, "Parameter out of range"},
		{"deck_count trop grand", "/api/deck/new/?deck_count=21", http.StatusBadRequest, "Parameter out of range"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := s.get(t, c.path)
			if status != c.status || body["error"] != c.message || body["success"] != false {
				t.Fatalf("expected %d %q, got %d %v", c.status, c.message, status, body)
			}
			if _, ok := body["deck_id"]; !ok {
				t.Fatalf("error response must contain deck_id: %v", body)
			}
		})
	}
}

// TestRouterErrors vérifie les réponses du routeur (mauvaise méthode, route inconnue).
//
// Paramètres :
//   - t : le test en cours
func TestRouterErrors(t *testing.T) {
	s := newTestServer(t, 0)
	cases := []struct {
		name   string
		method string
		path   string
		status int
	}{
		{"mauvaise méthode", http.MethodPost, "/api/deck/new/", http.StatusMethodNotAllowed},
		{"mauvaise méthode, pile", http.MethodDelete, "/api/deck/abc/pile/p/list/", http.StatusMethodNotAllowed},
		{"route inconnue", http.MethodGet, "/api/inconnu/", http.StatusNotFound},
		{"segment en trop", http.MethodGet, "/api/deck/new/extra/", http.StatusNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.routes.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
			if rec.Code != c.status {
				t.Fatalf("%s %s: expected %d, got %d", c.method, c.path, c.status, rec.Code)
			}
		})
	}
}

// TestCardNotFoundInPileDraw vérifie qu'on ne peut pas piger dans une pile une carte qui est dans une autre pile.
//
// Paramètres :
//   - t : le test en cours
func TestCardNotFoundInPileDraw(t *testing.T) {
	s := newTestServer(t, 0)
	d := "/api/deck/" + s.newDeck(t, "")
	s.getOK(t, d+"/draw/?count=2")
	s.getOK(t, d+"/pile/a/add/?cards=AS")
	s.getOK(t, d+"/pile/b/add/?cards=2S")

	status, body := s.get(t, d+"/pile/a/draw/?cards=2S")
	if status != http.StatusNotFound || body["error"] != "Card not found in pile" {
		t.Fatalf("got %d %v", status, body)
	}
}
