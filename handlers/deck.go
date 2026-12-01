/**
 * @file deck.go
 * @author Bibiane Gagné-Caron
 * @brief Handlers des endpoints de deck : création, pige, mélange et retour.
 */

package handlers

import (
	"net/http"
	"net/url"

	"Projet_Reseau/database"
	"Projet_Reseau/models"
	"Projet_Reseau/utils"
)

// newDeckOptions lit les paramètres deck_count, jokers_enabled et cards.
//
// Paramètres :
//   - q : les paramètres de la requête
//
// Retour : les options du deck, ou une erreur de paramètre.
func newDeckOptions(q url.Values) (database.NewDeckOptions, error) {
	var opts database.NewDeckOptions
	var err error
	if opts.DeckCount, err = utils.IntParam(q, "deck_count", 1, 1, maxDeckCount); err != nil {
		return opts, err
	}
	if opts.Jokers, err = utils.BoolParam(q, "jokers_enabled", false); err != nil {
		return opts, err
	}
	if opts.Cards, err = utils.CardsParam(q, "cards", false); err != nil {
		return opts, err
	}
	return opts, nil
}

// newDeck est le handler de /api/deck/new/ et /api/deck/new/shuffle/.
//
// Paramètres :
//   - shuffle : true pour mélanger le deck
//
// Retour : le handler de la route.
func (h *Handler) newDeck(shuffle bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		opts, err := newDeckOptions(r.URL.Query())
		if err != nil {
			writeError(w, "", err)
			return
		}
		opts.Shuffle = shuffle
		h.createDeck(w, r, opts, models.OpNewDeck)
	}
}

// newDeckDraw est le handler de /api/deck/new/draw/ : crée un deck mélangé et pige dans la même transaction.
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) newDeckDraw(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts, err := newDeckOptions(q)
	if err == nil {
		opts.Draw, err = utils.IntParam(q, "count", 1, 1, maxCards)
	}
	if err != nil {
		writeError(w, "", err)
		return
	}
	opts.Shuffle = true
	h.createDeck(w, r, opts, models.OpNewDeckDraw)
}

// createDeck crée le deck, l'ajoute au cache et répond.
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
//   - opts : les options du deck
//   - operation : nom de l'opération
func (h *Handler) createDeck(w http.ResponseWriter, r *http.Request, opts database.NewDeckOptions, operation string) {
	state, err := h.pool.NewDeck(r.Context(), opts)
	if err != nil {
		writeError(w, "", err)
		return
	}
	// Ajout au cache seulement après le Commit : le deck existe vraiment.
	h.cache.Add(state.DeckID, state.DeckCount)
	h.writeState(w, state, opts.Draw == 0)
	h.recordHistory(r, operation, state.DeckID)
}

// draw est le handler de /api/deck/{deck_id}/draw/?count=
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) draw(w http.ResponseWriter, r *http.Request) {
	deckID := r.PathValue("deck_id")
	if err := h.cache.Check(deckID, false); err != nil {
		writeError(w, deckID, err)
		return
	}
	count, err := utils.IntParam(r.URL.Query(), "count", 1, 1, maxCards)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	state, err := h.pool.Draw(r.Context(), deckID, count)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	h.writeState(w, state, false)
	h.recordHistory(r, models.OpDraw, deckID)
}

// shuffle est le handler de /api/deck/{deck_id}/shuffle/?remaining=
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) shuffle(w http.ResponseWriter, r *http.Request) {
	deckID := r.PathValue("deck_id")
	if err := h.cache.Check(deckID, false); err != nil {
		writeError(w, deckID, err)
		return
	}
	remainingOnly, err := utils.BoolParam(r.URL.Query(), "remaining", false)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	state, err := h.pool.Shuffle(r.Context(), deckID, remainingOnly)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	h.writeState(w, state, true)
	h.recordHistory(r, models.OpShuffle, deckID)
}

// returnToDeck est le handler de /api/deck/{deck_id}/return/?cards=
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) returnToDeck(w http.ResponseWriter, r *http.Request) {
	deckID := r.PathValue("deck_id")
	if err := h.cache.Check(deckID, false); err != nil {
		writeError(w, deckID, err)
		return
	}
	codes, err := utils.CardsParam(r.URL.Query(), "cards", false)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	state, err := h.pool.ReturnToDeck(r.Context(), deckID, codes)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	h.writeState(w, state, true)
	h.recordHistory(r, models.OpReturn, deckID)
}
