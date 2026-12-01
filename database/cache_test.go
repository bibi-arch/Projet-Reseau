/**
 * @file cache_test.go
 * @author Bibiane Gagné-Caron
 * @brief Tests du cache des decks (vérification, accès concurrents, chargement).
 */

package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"

	"Projet_Reseau/models"
)

// TestDeckCacheCheck vérifie que Check refuse un deck inconnu et les piles sur un deck multiple.
//
// Paramètres :
//   - t : le test en cours
func TestDeckCacheCheck(t *testing.T) {
	cache := NewDeckCache()
	cache.Add("single", 1)
	cache.Add("multi", 6)

	cases := []struct {
		name          string
		deckID        string
		pileOperation bool
		err           error
	}{
		{"unknown deck", "unknown", false, models.ErrDeckNotFound},
		{"unknown deck, pile operation", "unknown", true, models.ErrDeckNotFound},
		{"single deck", "single", false, nil},
		{"single deck, pile operation", "single", true, nil},
		{"multiple decks", "multi", false, nil},
		{"multiple decks, pile operation", "multi", true, models.ErrPileOperationsNotAllowed},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := cache.Check(c.deckID, c.pileOperation); !errors.Is(err, c.err) {
				t.Errorf("expected error %v, got %v", c.err, err)
			}
		})
	}
}

// TestDeckCacheConcurrentAccess fait des ajouts et des lectures en même temps dans le cache pour que -race détecte un accès non protégé.
//
// Paramètres :
//   - t : le test en cours
func TestDeckCacheConcurrentAccess(t *testing.T) {
	c := NewDeckCache()
	const n = 100

	// Lectures et ajouts en même temps : -race signale tout accès non protégé.
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			c.Add(fmt.Sprintf("deck%d", i), 1)
		}()
		go func() {
			defer wg.Done()
			c.Check(fmt.Sprintf("deck%d", i), true)
		}()
	}
	wg.Wait()

	for i := range n {
		if err := c.Check(fmt.Sprintf("deck%d", i), false); err != nil {
			t.Fatalf("deck%d: %v", i, err)
		}
	}
}

// TestDeckCacheLoad vérifie que Load charge les decks déjà présents dans la base.
//
// Paramètres :
//   - t : le test en cours
func TestDeckCacheLoad(t *testing.T) {
	db := newTestDB(t)
	p := newTestPool(t, db, 1, 0)

	_, err := p.Write(context.Background(), "insert_decks", func(ctx context.Context, tx *sql.Tx) (any, error) {
		_, err := tx.ExecContext(ctx, "INSERT INTO decks (id, deck_count) VALUES ('single', 1), ('multi', 6)")
		return nil, err
	})
	if err != nil {
		t.Fatal(err)
	}

	c := NewDeckCache()
	if err := c.Load(context.Background(), p); err != nil {
		t.Fatal(err)
	}

	if err := c.Check("single", true); err != nil {
		t.Errorf("single: %v", err)
	}
	if err := c.Check("multi", true); !errors.Is(err, models.ErrPileOperationsNotAllowed) {
		t.Errorf("multi: expected %v, got %v", models.ErrPileOperationsNotAllowed, err)
	}
	if err := c.Check("unknown", false); !errors.Is(err, models.ErrDeckNotFound) {
		t.Errorf("unknown: expected %v, got %v", models.ErrDeckNotFound, err)
	}
}
