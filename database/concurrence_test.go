/**
 * @file concurrence_test.go
 * @author Bibiane Gagné-Caron
 * @brief Tests de concurrence : piges simultanées, intégrité et isolation des decks.
 */

package database

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"Projet_Reseau/models"
	"Projet_Reseau/utils"
)

// newDeck crée un deck pour un test (1 paquet par défaut).
//
// Paramètres :
//   - t : le test ou le benchmark en cours
//   - p : le worker pool
//   - opts : les options du deck
//
// Retour : l'état du deck créé.
func newDeck(t testing.TB, p *WorkerPool, opts NewDeckOptions) models.DeckState {
	t.Helper()
	if opts.DeckCount == 0 {
		opts.DeckCount = 1
	}
	state, err := p.NewDeck(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// drawConcurrently lance n piges simultanées de count cartes et arrête le test s'il y a une erreur.
//
// Paramètres :
//   - t : le test en cours
//   - p : le worker pool
//   - deckID : identifiant du deck
//   - n : nombre de piges
//   - count : nombre de cartes par pige
//
// Retour : tous les codes de cartes reçus.
func drawConcurrently(t *testing.T, p *WorkerPool, deckID string, n, count int) []string {
	t.Helper()
	codes, err := tryDrawConcurrently(p, deckID, n, count)
	if err != nil {
		t.Fatalf("draw: %v", err)
	}
	return codes
}

// tryDrawConcurrently lance n piges simultanées de count cartes.
//
// Pas de t.Fatal ici, donc on peut l'appeler depuis une autre goroutine.
//
// Paramètres :
//   - p : le worker pool
//   - deckID : identifiant du deck
//   - n : nombre de piges
//   - count : nombre de cartes par pige
//
// Retour : tous les codes reçus, et la première erreur s'il y en a une.
func tryDrawConcurrently(p *WorkerPool, deckID string, n, count int) ([]string, error) {
	var mu sync.Mutex // protège codes, rempli par toutes les goroutines
	var codes []string
	var wg sync.WaitGroup
	errs := make(chan error, n)

	for range n {
		wg.Go(func() {
			state, err := p.Draw(context.Background(), deckID, count)
			if err != nil {
				errs <- err
				return
			}
			mu.Lock()
			for _, c := range state.Cards {
				codes = append(codes, c.Code)
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	close(errs)
	return codes, <-errs // nil si aucune erreur
}

// TestConcurrentDraw52 fait 52 piges simultanées sur un deck non mélangé et vérifie qu'on reçoit les 52 cartes, chacune une seule fois.
//
// Paramètres :
//   - t : le test en cours
func TestConcurrentDraw52(t *testing.T) {
	p := newTestPool(t, newTestDB(t), 3, 0)
	deck := newDeck(t, p, NewDeckOptions{})

	got := drawConcurrently(t, p, deck.DeckID, 52, 1)

	want := utils.NewOrder(1, false)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("expected the 52 cards once each, got %d cards: %v", len(got), got)
	}
	if _, err := p.Draw(context.Background(), deck.DeckID, 1); !errors.Is(err, models.ErrDeckEmpty) {
		t.Fatalf("expected ErrDeckEmpty, got %v", err)
	}
}

// TestConcurrentDrawIntegrity fait 150 piges de 2 cartes sur un deck de 6 paquets et vérifie qu'aucune carte n'est perdue ou en double.
//
// Paramètres :
//   - t : le test en cours
func TestConcurrentDrawIntegrity(t *testing.T) {
	p := newTestPool(t, newTestDB(t), 3, 0)
	deck := newDeck(t, p, NewDeckOptions{DeckCount: 6})

	start := time.Now()
	got := drawConcurrently(t, p, deck.DeckID, 150, 2)
	elapsed := time.Since(start)
	t.Logf("150 piges en %v (%.0f piges/s)", elapsed, 150/elapsed.Seconds())

	want := utils.NewOrder(6, false)[:300]
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("drawn cards do not match the top 300 cards")
	}

	state, err := p.Draw(context.Background(), deck.DeckID, 12)
	if err != nil {
		t.Fatal(err)
	}
	if state.Remaining != 0 {
		t.Fatalf("expected 0 cards left, got %d", state.Remaining)
	}
}

// TestDeckIsolation pige dans plusieurs decks en même temps et vérifie que chaque deck reçoit ses propres 52 cartes.
//
// Paramètres :
//   - t : le test en cours
func TestDeckIsolation(t *testing.T) {
	p := newTestPool(t, newTestDB(t), 3, 0)
	const decks = 5
	ids := make([]string, decks)
	for i := range ids {
		ids[i] = newDeck(t, p, NewDeckOptions{Shuffle: i%2 == 0}).DeckID
	}

	results := make([][]string, decks)
	errs := make([]error, decks)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			// Chaque goroutine a sa propre case, donc pas besoin de mutex.
			results[i], errs[i] = tryDrawConcurrently(p, id, 52, 1)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}

	want := utils.NewOrder(1, false)
	slices.Sort(want)
	for i, got := range results {
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("deck %d: expected its own 52 cards, got %d", i, len(got))
		}
	}
}

// TestConcurrentPileIntegrity fait des piges, des ajouts aux piles et des retours en même temps et vérifie qu'il y a toujours 52 cartes au total.
//
// Paramètres :
//   - t : le test en cours
func TestConcurrentPileIntegrity(t *testing.T) {
	p := newTestPool(t, newTestDB(t), 3, 0)
	deckID := newDeck(t, p, NewDeckOptions{}).DeckID
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			state, err := p.Draw(ctx, deckID, 1)
			if err != nil {
				return // deck vide : possible selon l'ordre
			}
			code := state.Cards[0].Code
			pile := []string{"p1", "p2", "p3"}[i%3]
			if _, err := p.AddToPile(ctx, deckID, pile, []string{code}); err != nil {
				t.Errorf("add %s: %v", code, err)
			}
			if i%4 == 0 {
				p.ReturnPile(ctx, deckID, pile, nil)
			}
		})
	}
	wg.Wait()

	state, err := p.ListPile(ctx, deckID, "p1")
	if err != nil {
		t.Fatal(err)
	}
	total := state.Remaining
	for _, pile := range state.Piles {
		total += pile.Remaining
	}
	if total != 52 {
		t.Fatalf("deck + piles = %d cards, expected 52 (every drawn card was put in a pile)", total)
	}
}

// TestDrawOrderAfterShuffle vérifie qu'après un mélange, deux piges de 26 cartes donnent 52 cartes différentes.
//
// Paramètres :
//   - t : le test en cours
func TestDrawOrderAfterShuffle(t *testing.T) {
	p := newTestPool(t, newTestDB(t), 1, 0)
	ctx := context.Background()
	deckID := newDeck(t, p, NewDeckOptions{}).DeckID

	if _, err := p.Shuffle(ctx, deckID, false); err != nil {
		t.Fatal(err)
	}
	// L'ordre est enregistré : deux piges successives donnent la suite de l'ordre, sans doublon.
	first, err := p.Draw(ctx, deckID, 26)
	if err != nil {
		t.Fatal(err)
	}
	second, err := p.Draw(ctx, deckID, 26)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, c := range append(first.Cards, second.Cards...) {
		if seen[c.Code] {
			t.Fatalf("card %s drawn twice", c.Code)
		}
		seen[c.Code] = true
	}
	if len(seen) != 52 {
		t.Fatalf("expected 52 distinct cards, got %d", len(seen))
	}
}

// TestReturnGoesToBottom vérifie qu'une carte retournée au deck va en dessous.
//
// Paramètres :
//   - t : le test en cours
func TestReturnGoesToBottom(t *testing.T) {
	p := newTestPool(t, newTestDB(t), 1, 0)
	ctx := context.Background()
	deckID := newDeck(t, p, NewDeckOptions{Cards: []string{"AS", "2S", "3S"}}).DeckID

	if _, err := p.Draw(ctx, deckID, 1); err != nil { // AS
		t.Fatal(err)
	}
	if _, err := p.ReturnToDeck(ctx, deckID, nil); err != nil {
		t.Fatal(err)
	}
	state, err := p.Draw(ctx, deckID, 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range state.Cards {
		got = append(got, c.Code)
	}
	if want := []string{"2S", "3S", "AS"}; !slices.Equal(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}
