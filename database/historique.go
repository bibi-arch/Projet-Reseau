/**
 * @file historique.go
 * @author Bibiane Gagné-Caron
 * @brief Ajout d'une opération dans la table historique.
 */

package database

import (
	"context"
	"database/sql"
	"time"

	"Projet_Reseau/models"
)

// AddHistory ajoute une opération dans la table historique, avec un job d'écriture.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - at : heure de l'opération
//   - requestID : identifiant de la requête
//   - operation : nom de l'opération
//   - deckID : identifiant du deck
//
// Retour : une erreur si l'opération échoue, sinon nil.
func (p *WorkerPool) AddHistory(ctx context.Context, at time.Time, requestID, operation, deckID string) error {
	_, err := p.Write(ctx, models.OpHistory, func(ctx context.Context, tx *sql.Tx) (any, error) {
		_, err := tx.ExecContext(ctx, "INSERT INTO historique (timestamp, request_id, operation, deck_id) VALUES (?, ?, ?, ?)",
			at.UTC().Format("2006-01-02 15:04:05.000"), requestID, operation, deckID)
		return nil, err
	})
	return err
}
