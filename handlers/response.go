/**
 * @file response.go
 * @author Bibiane Gagné-Caron
 * @brief Réponses JSON et association des erreurs aux messages et codes HTTP de l'API.
 */

package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"Projet_Reseau/models"
	"Projet_Reseau/utils"
)

// apiError associe une erreur sentinelle au message exact de l'API et à son code HTTP.
type apiError struct {
	err     error
	status  int
	message string
}

var apiErrors = []apiError{
	{models.ErrDeckNotFound, http.StatusNotFound, "Deck not found"},
	{models.ErrNotEnoughCards, http.StatusBadRequest, "Not enough cards remaining"},
	{models.ErrDeckEmpty, http.StatusBadRequest, "Deck is empty"},

	{models.ErrInvalidCardCode, http.StatusBadRequest, "Invalid card code"},
	{models.ErrCardNotFoundInPile, http.StatusNotFound, "Card not found in pile"},
	{models.ErrDuplicateCardsInRequest, http.StatusBadRequest, "Duplicate cards in request"},
	{models.ErrCardNotFoundInDeck, http.StatusNotFound, "Card not found in deck"},

	{models.ErrPileNotFound, http.StatusNotFound, "Pile not found"},
	{models.ErrPileEmpty, http.StatusBadRequest, "Pile is empty"},
	{models.ErrPileOperationsNotAllowed, http.StatusBadRequest, "Pile operations not supported with multiple decks"},

	{models.ErrRequestTimeout, http.StatusServiceUnavailable, "Request timeout"},
	{models.ErrDatabase, http.StatusInternalServerError, "Database error"},
	{models.ErrInternalServer, http.StatusInternalServerError, "Internal server error"},

	{models.ErrInvalidParameter, http.StatusBadRequest, "Invalid parameter"},
	{models.ErrParameterOutOfRange, http.StatusBadRequest, "Parameter out of range"},
}

// errorStatus trouve le code HTTP et le message de l'API pour une erreur.
//
// Paramètres :
//   - err : l'erreur
//
// Retour : le code HTTP et le message (500 si l'erreur est inconnue).
func errorStatus(err error) (int, string) {
	for _, e := range apiErrors {
		if errors.Is(err, e.err) {
			return e.status, e.message
		}
	}
	return http.StatusInternalServerError, "Internal server error"
}

// writeJSON écrit une réponse JSON.
//
// Paramètres :
//   - w : la réponse HTTP
//   - status : le code HTTP
//   - v : la valeur à encoder
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

// writeError écrit une réponse d'erreur avec le bon code HTTP et le bon message.
//
// Paramètres :
//   - w : la réponse HTTP
//   - deckID : identifiant du deck (peut être vide)
//   - err : l'erreur
func writeError(w http.ResponseWriter, deckID string, err error) {
	status, message := errorStatus(err)
	if status >= http.StatusInternalServerError {
		log.Printf("deck %q: %v", deckID, err)
	}
	writeJSON(w, status, models.ErrorResponse{Success: false, DeckID: deckID, Error: message})
}

// writeState répond avec l'état du deck.
//
// Le champ shuffled est ajouté seulement pour les endpoints où l'API originale le renvoie.
//
// Paramètres :
//   - w : la réponse HTTP
//   - state : l'état du deck
//   - withShuffled : true pour ajouter le champ shuffled
func (h *Handler) writeState(w http.ResponseWriter, state models.DeckState, withShuffled bool) {
	resp := models.Response{
		Success:   true,
		DeckID:    state.DeckID,
		Remaining: state.Remaining,
		Cards:     h.withImages(state.Cards),
	}
	if withShuffled {
		resp.Shuffled = &state.Shuffled
	}
	if state.Piles != nil {
		resp.Piles = make(map[string]models.PileInfo, len(state.Piles))
		for name, pile := range state.Piles {
			resp.Piles[name] = models.PileInfo{Remaining: pile.Remaining, Cards: h.withImages(pile.Cards)}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// withImages ajoute l'URL de l'image à chaque carte.
//
// Paramètres :
//   - cards : les cartes
//
// Retour : une copie des cartes avec leur image (nil reste nil).
func (h *Handler) withImages(cards []models.Card) []models.Card {
	if cards == nil {
		return nil
	}
	out := make([]models.Card, len(cards))
	for i, c := range cards {
		c.Image = utils.ImageURL(h.cfg.BaseURL, c.Code)
		out[i] = c
	}
	return out
}
