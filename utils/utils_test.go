/**
 * @file utils_test.go
 * @author Bibiane Gagné-Caron
 * @brief Tests des fonctions utilitaires.
 */

package utils

import (
	"Projet_Reseau/models"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// TestCardFromCode teste la conversion des codes de cartes, valides et invalides.
//
// Paramètres :
//   - t : le test en cours
func TestCardFromCode(t *testing.T) {
	cases := []struct {
		name     string
		code     string
		expected models.Card
		err      error
	}{
		{"As de pique", "AS", models.Card{Code: "AS", Value: "AS", Image: "http://localhost:8080/static/img/AS.svg", Suit: "PIQUE"}, nil},
		{"Code à 3 caractères", "10H", models.Card{Code: "10H", Value: "10", Image: "http://localhost:8080/static/img/10H.svg", Suit: "COEUR"}, nil},
		{"Roi de carreau", "KD", models.Card{Code: "KD", Value: "ROI", Image: "http://localhost:8080/static/img/KD.svg", Suit: "CARREAU"}, nil},
		{"Reine de trèfle", "QC", models.Card{Code: "QC", Value: "REINE", Image: "http://localhost:8080/static/img/QC.svg", Suit: "TREFLE"}, nil},
		{"Valet de coeur", "JH", models.Card{Code: "JH", Value: "VALET", Image: "http://localhost:8080/static/img/JH.svg", Suit: "COEUR"}, nil},
		{"Minuscules", "as", models.Card{Code: "AS", Value: "AS", Image: "http://localhost:8080/static/img/AS.svg", Suit: "PIQUE"}, nil},
		{"Espace autour", " 10H ", models.Card{Code: "10H", Value: "10", Image: "http://localhost:8080/static/img/10H.svg", Suit: "COEUR"}, nil},
		{"Joker noir", "X1", models.Card{Code: "X1", Value: "JOKER", Image: "http://localhost:8080/static/img/X1.svg", Suit: "NOIR"}, nil},
		{"Joker rouge", "X2", models.Card{Code: "X2", Value: "JOKER", Image: "http://localhost:8080/static/img/X2.svg", Suit: "ROUGE"}, nil},
		{"Joker minuscule", "x1", models.Card{Code: "X1", Value: "JOKER", Image: "http://localhost:8080/static/img/X1.svg", Suit: "NOIR"}, nil},
		{"Chaîne vide", "", models.Card{}, models.ErrInvalidCardCode},
		{"Longueur 1", "A", models.Card{}, models.ErrInvalidCardCode},
		{"Longueur 4", "10HC", models.Card{}, models.ErrInvalidCardCode},
		{"Valeur invalide", "1H", models.Card{}, models.ErrInvalidCardCode},
		{"Couleur invalide", "ASD", models.Card{}, models.ErrInvalidCardCode},
		{"10 sans couleur", "10", models.Card{}, models.ErrInvalidCardCode},
		{"Faux joker", "X3", models.Card{}, models.ErrInvalidCardCode},
		{"Exemple de l'énoncé", "99Z", models.Card{}, models.ErrInvalidCardCode},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			card, err := CardFromCode(c.code, "http://localhost:8080")
			if !errors.Is(err, c.err) {
				t.Errorf("Expected error %v, got %v", c.err, err)
			}
			if card != c.expected {
				t.Errorf("Expected card %+v, got %+v", c.expected, card)
			}
		})
	}
}

// TestNewOrder vérifie le nombre de cartes d'un deck neuf, avec ou sans jokers.
//
// Paramètres :
//   - t : le test en cours
func TestNewOrder(t *testing.T) {
	cases := []struct {
		name      string
		deckCount int
		jokers    bool
		length    int
	}{
		{"1 deck without jokers", 1, false, 52},
		{"1 deck with jokers", 1, true, 54},
		{"2 decks without jokers", 2, false, 104},
		{"2 decks with jokers", 2, true, 108},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			codes := NewOrder(c.deckCount, c.jokers)
			if len(codes) != c.length {
				t.Errorf("Expected length %d, got %d", c.length, len(codes))
			}
		})
	}
}

// TestParseCodes teste la lecture d'une liste de codes (espaces, doublons, virgules en trop).
//
// Paramètres :
//   - t : le test en cours
func TestParseCodes(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		expected []string
		err      error
	}{
		{"Un seul code", "AS", []string{"AS"}, nil},
		{"Minuscule et espaces", " 10h , kd ", []string{"10H", "KD"}, nil},
		{"Codes valides séparés par des virgules", "AS,10H,KD", []string{"AS", "10H", "KD"}, nil},
		{"Valides avec jokers", "AS,X1,10H,X2,KD", []string{"AS", "X1", "10H", "X2", "KD"}, nil},
		{"Chaine vide", "", nil, models.ErrInvalidParameter},
		{"Code invalide", "AS,10H,KD,99Z", nil, models.ErrInvalidCardCode},
		{"Doublons avec la casse", "as,AS", nil, models.ErrDuplicateCardsInRequest},
		{"Virgule à la fin", "AS,10H,KD,", nil, models.ErrInvalidCardCode},
		{"Virgule au début", ",AS,10H,KD", nil, models.ErrInvalidCardCode},
		{"Deux virgules consécutives", "AS,10H,,KD", nil, models.ErrInvalidCardCode},
		{"Juste des virgules", ",,,", nil, models.ErrInvalidCardCode},
		{"Juste des espaces", "   ", nil, models.ErrInvalidParameter},
		{"Ordre conservé", "KD,AS,10H", []string{"KD", "AS", "10H"}, nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			codes, err := ParseCodes(c.input)
			if !errors.Is(err, c.err) {
				t.Errorf("Expected error %v, got %v", c.err, err)
			}
			if !slices.Equal(c.expected, codes) {
				t.Errorf("Expected codes %v, got %v", c.expected, codes)
			}
		})
	}
}

// TestIntParam teste la lecture d'un paramètre entier.
//
// Paramètres :
//   - t : le test en cours
func TestIntParam(t *testing.T) {
	cases := []struct {
		name     string
		query    string
		expected int
		err      error
	}{
		{"Absent : défaut", "", 1, nil},
		{"Valeur valide", "count=5", 5, nil},
		{"Borne haute", "count=20", 20, nil},
		{"Non entier", "count=abc", 0, models.ErrInvalidParameter},
		{"Négatif", "count=-1", 0, models.ErrParameterOutOfRange},
		{"Trop grand", "count=21", 0, models.ErrParameterOutOfRange},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q, _ := url.ParseQuery(c.query)
			n, err := IntParam(q, "count", 1, 1, 20)
			if !errors.Is(err, c.err) || n != c.expected {
				t.Errorf("Expected %d, %v ; got %d, %v", c.expected, c.err, n, err)
			}
		})
	}
}

// TestBoolParam teste la lecture d'un paramètre booléen.
//
// Paramètres :
//   - t : le test en cours
func TestBoolParam(t *testing.T) {
	cases := []struct {
		name     string
		query    string
		expected bool
		err      error
	}{
		{"Absent : défaut", "", false, nil},
		{"true", "jokers_enabled=true", true, nil},
		{"false", "jokers_enabled=false", false, nil},
		{"Invalide", "jokers_enabled=oui", false, models.ErrInvalidParameter},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q, _ := url.ParseQuery(c.query)
			b, err := BoolParam(q, "jokers_enabled", false)
			if !errors.Is(err, c.err) || b != c.expected {
				t.Errorf("Expected %v, %v ; got %v, %v", c.expected, c.err, b, err)
			}
		})
	}
}

// TestCardsParam teste la lecture du paramètre cards.
//
// Paramètres :
//   - t : le test en cours
func TestCardsParam(t *testing.T) {
	cases := []struct {
		name     string
		query    string
		required bool
		expected []string
		err      error
	}{
		{"Absent et optionnel", "", false, nil, nil},
		{"Absent et requis", "", true, nil, models.ErrInvalidParameter},
		{"Vide", "cards=", false, nil, models.ErrInvalidParameter},
		{"Valide", "cards=as,2s", true, []string{"AS", "2S"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q, _ := url.ParseQuery(c.query)
			got, err := CardsParam(q, "cards", c.required)
			if !errors.Is(err, c.err) || !slices.Equal(got, c.expected) {
				t.Errorf("Expected %v, %v ; got %v, %v", c.expected, c.err, got, err)
			}
		})
	}
}

// TestNewDeckID vérifie que 1000 identifiants générés sont valides et tous différents.
//
// Paramètres :
//   - t : le test en cours
func TestNewDeckID(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		id := NewDeckID()
		if len(id) != 12 || strings.Trim(id, idChars) != "" {
			t.Fatalf("invalid id %q", id)
		}
		seen[id] = true
	}
	if len(seen) < 1000 {
		t.Fatalf("expected 1000 distinct ids, got %d", len(seen))
	}
}
