/**
 * @file bench_test.go
 * @author Bibiane Gagné-Caron
 * @brief Benchmarks de la pige et de la création d'un deck.
 */

package database

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"Projet_Reseau/models"
)

// newBenchPool crée une base temporaire et un pool avec 3 lecteurs pour les benchmarks.
//
// Paramètres :
//   - b : le benchmark en cours
//
// Retour : le pool, fermé automatiquement à la fin du benchmark.
func newBenchPool(b *testing.B) *WorkerPool {
	b.Helper()
	db, err := InitDB(filepath.Join(b.TempDir(), "bench.db"), 3)
	if err != nil {
		b.Fatal(err)
	}
	p, err := NewWorkerPool(db, 3)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		p.Close()
		db.Close()
	})
	return p
}

// BenchmarkDraw mesure le temps d'une pige d'une carte (un job d'écriture, une transaction).
//
// Paramètres :
//   - b : le benchmark en cours
func BenchmarkDraw(b *testing.B) {
	p := newBenchPool(b)
	ctx := context.Background()
	deckID := newDeck(b, p, NewDeckOptions{DeckCount: maxDeckCountBench}).DeckID

	for b.Loop() {
		_, err := p.Draw(ctx, deckID, 1)
		if errors.Is(err, models.ErrDeckEmpty) {
			b.StopTimer()
			if _, err := p.Shuffle(ctx, deckID, false); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
			continue
		}
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkDrawParallel mesure la pige quand plusieurs goroutines pigent en même temps.
//
// Paramètres :
//   - b : le benchmark en cours
func BenchmarkDrawParallel(b *testing.B) {
	p := newBenchPool(b)
	ctx := context.Background()
	deckID := newDeck(b, p, NewDeckOptions{DeckCount: maxDeckCountBench}).DeckID

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, err := p.Draw(ctx, deckID, 1)
			if errors.Is(err, models.ErrDeckEmpty) {
				// Le deck se vide : on le remet en jeu (rare, 1040 cartes).
				p.Shuffle(ctx, deckID, false)
				continue
			}
			if err != nil {
				b.Error(err)
				return
			}
		}
	})
}

// BenchmarkNewDeck mesure la création d'un deck mélangé de 52 cartes.
//
// Paramètres :
//   - b : le benchmark en cours
func BenchmarkNewDeck(b *testing.B) {
	p := newBenchPool(b)
	ctx := context.Background()
	for b.Loop() {
		if _, err := p.NewDeck(ctx, NewDeckOptions{DeckCount: 1, Shuffle: true}); err != nil {
			b.Fatal(err)
		}
	}
}

const maxDeckCountBench = 20
