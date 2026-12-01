/**
 * @file historique.go
 * @author Bibiane Gagné-Caron
 * @brief Écriture de l'historique en arrière-plan, après la réponse.
 */

package handlers

import (
	"context"
	"log"
	"net/http"
	"time"
)

// recordHistory écrit l'opération dans l'historique après la réponse, dans une goroutine.
//
// Paramètres :
//   - r : la requête (pour l'identifiant de requête)
//   - operation : nom de l'opération
//   - deckID : identifiant du deck
func (h *Handler) recordHistory(r *http.Request, operation, deckID string) {
	at := time.Now()
	// WithoutCancel : pas annulé quand le handler a fini.
	ctx := context.WithoutCancel(r.Context())

	h.history.Go(func() {
		// recover ici aussi, le middleware ne voit pas cette goroutine.
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("history panic: %v", rec)
			}
		}()
		ctx, cancel := context.WithTimeout(ctx, historyTimeout)
		defer cancel()
		if err := h.pool.AddHistory(ctx, at, RequestIDFrom(ctx), operation, deckID); err != nil {
			log.Printf("history %s %s: %v", operation, deckID, err)
		}
	})
}
