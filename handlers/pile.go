/**
 * @file pile.go
 * @author Bibiane Gagné-Caron
 * @brief Handlers des endpoints de piles.
 */

package handlers

import (
	"net/http"

	"Projet_Reseau/models"
	"Projet_Reseau/utils"
)

const (
	drawTop    = models.DrawTop
	drawBottom = models.DrawBottom
	drawRandom = models.DrawRandom
)

// pileTarget lit deck_id et pile_name, et refuse un deck inconnu ou multiple sans passer par la base.
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
//
// Retour : le deck_id, le nom de la pile, et false si une erreur a déjà été envoyée.
func (h *Handler) pileTarget(w http.ResponseWriter, r *http.Request) (deckID, pile string, ok bool) {
	deckID, pile = r.PathValue("deck_id"), r.PathValue("pile_name")
	if err := h.cache.Check(deckID, true); err != nil {
		writeError(w, deckID, err)
		return "", "", false
	}
	if pile == "" || len(pile) > maxPileName {
		writeError(w, deckID, models.ErrInvalidParameter)
		return "", "", false
	}
	return deckID, pile, true
}

// pileAdd est le handler de /api/deck/{deck_id}/pile/{pile_name}/add/?cards=
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) pileAdd(w http.ResponseWriter, r *http.Request) {
	deckID, pile, ok := h.pileTarget(w, r)
	if !ok {
		return
	}
	codes, err := utils.CardsParam(r.URL.Query(), "cards", true)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	state, err := h.pool.AddToPile(r.Context(), deckID, pile, codes)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	h.writeState(w, state, false)
	h.recordHistory(r, models.OpPileAdd, deckID)
}

// pileList est le handler de /api/deck/{deck_id}/pile/{pile_name}/list/ (lecture, donc pas d'historique).
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) pileList(w http.ResponseWriter, r *http.Request) {
	deckID, pile, ok := h.pileTarget(w, r)
	if !ok {
		return
	}
	state, err := h.pool.ListPile(r.Context(), deckID, pile)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	h.writeState(w, state, false)
}

// pileShuffle est le handler de /api/deck/{deck_id}/pile/{pile_name}/shuffle/
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) pileShuffle(w http.ResponseWriter, r *http.Request) {
	deckID, pile, ok := h.pileTarget(w, r)
	if !ok {
		return
	}
	state, err := h.pool.ShufflePile(r.Context(), deckID, pile)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	h.writeState(w, state, false)
	h.recordHistory(r, models.OpPileShuffle, deckID)
}

// pileDraw est le handler de /api/deck/{deck_id}/pile/{pile_name}/draw/ (et top/, bottom/, random/).
//
// Paramètres :
//   - mode : d'où piger dans la pile
//
// Retour : le handler de la route.
func (h *Handler) pileDraw(mode models.PileDrawMode) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deckID, pile, ok := h.pileTarget(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		codes, err := utils.CardsParam(q, "cards", false)
		if err != nil {
			writeError(w, deckID, err)
			return
		}
		count, err := utils.IntParam(q, "count", 1, 1, maxCards)
		if err != nil {
			writeError(w, deckID, err)
			return
		}
		state, err := h.pool.DrawFromPile(r.Context(), deckID, pile, mode, codes, count)
		if err != nil {
			writeError(w, deckID, err)
			return
		}
		h.writeState(w, state, false)
		h.recordHistory(r, models.OpPileDraw, deckID)
	}
}

// pileReturn est le handler de /api/deck/{deck_id}/pile/{pile_name}/return/?cards=
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) pileReturn(w http.ResponseWriter, r *http.Request) {
	deckID, pile, ok := h.pileTarget(w, r)
	if !ok {
		return
	}
	codes, err := utils.CardsParam(r.URL.Query(), "cards", false)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	state, err := h.pool.ReturnPile(r.Context(), deckID, pile, codes)
	if err != nil {
		writeError(w, deckID, err)
		return
	}
	h.writeState(w, state, true)
	h.recordHistory(r, models.OpPileReturn, deckID)
}
