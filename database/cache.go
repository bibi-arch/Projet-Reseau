/**
 * @file cache.go
 * @author Bibiane Gagné-Caron
 * @brief Cache des decks en mémoire (deck_id -> deck_count), protégé par un sync.RWMutex.
 */

package database

import (
	"context"
	"database/sql"
	"sync"

	"Projet_Reseau/models"
)

type DeckCache struct {
	// Toujours passer par mu pour lire ou modifier decks.
	mu    sync.RWMutex
	decks map[string]int // deck_id -> deck_count
}

// NewDeckCache crée un cache de decks vide.
//
// Retour : le nouveau cache.
func NewDeckCache() *DeckCache {
	return &DeckCache{decks: make(map[string]int)}
}

// Load charge les decks existants dans le cache au démarrage.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - pool : le pool utilisé pour lire la table decks
//
// Retour : une erreur si la lecture échoue.
func (c *DeckCache) Load(ctx context.Context, pool *WorkerPool) error {
	data, err := pool.Read(ctx, "load_cache", func(ctx context.Context, db *sql.DB) (any, error) {
		rows, err := db.QueryContext(ctx, "SELECT id, deck_count FROM decks")
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		decks := make(map[string]int)
		for rows.Next() {
			var id string
			var count int
			if err := rows.Scan(&id, &count); err != nil {
				return nil, err
			}
			decks[id] = count
		}
		return decks, rows.Err()
	})
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.decks = data.(map[string]int)
	return nil
}

// Add ajoute un deck dans le cache.
//
// À appeler seulement après le Commit de la création du deck.
//
// Paramètres :
//   - deckID : identifiant du deck
//   - deckCount : nombre de paquets du deck
func (c *DeckCache) Add(deckID string, deckCount int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.decks[deckID] = deckCount
}

// Check vérifie que le deck existe et, pour une opération de pile, qu'il n'a qu'un seul paquet.
//
// Paramètres :
//   - deckID : identifiant du deck
//   - pileOperation : true si c'est une opération de pile
//
// Retour : ErrDeckNotFound, ErrPileOperationsNotAllowed ou nil.
func (c *DeckCache) Check(deckID string, pileOperation bool) error {
	c.mu.RLock()
	defer c.mu.RUnlock()

	count, ok := c.decks[deckID]
	if !ok {
		return models.ErrDeckNotFound
	}
	if pileOperation && count > 1 {
		return models.ErrPileOperationsNotAllowed
	}
	return nil
}
