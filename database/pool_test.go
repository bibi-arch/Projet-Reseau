/**
 * @file pool_test.go
 * @author Bibiane Gagné-Caron
 * @brief Tests du worker pool : arrêt propre, timeout, écritures concurrentes et rollback.
 */

package database

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Projet_Reseau/models"
)

// newTestDB crée une base dans un dossier temporaire (pas ":memory:").
//
// Paramètres :
//   - t : le test en cours
//
// Retour : la base, fermée à la fin du test.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := InitDB(filepath.Join(t.TempDir(), "test.db"), 3)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// newTestPool crée un pool pour un test, fermé à la fin du test.
//
// Paramètres :
//   - t : le test en cours
//   - db : la base
//   - readers : nombre de lecteurs
//   - slowdown : délai avant chaque job
//
// Retour : le pool.
func newTestPool(t *testing.T, db *sql.DB, readers int, slowdown time.Duration) *WorkerPool {
	t.Helper()
	p, err := newWorkerPool(db, readers, slowdown)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// insertHistory est un job d'écriture de test qui ajoute une ligne dans historique.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - tx : la transaction en cours
//
// Retour : nil et l'erreur de l'insertion.
func insertHistory(ctx context.Context, tx *sql.Tx) (any, error) {
	_, err := tx.ExecContext(ctx, "INSERT INTO historique (request_id, operation, deck_id) VALUES ('r', 'test', 'd')")
	return nil, err
}

// countHistory compte les lignes de la table historique.
//
// Paramètres :
//   - t : le test en cours
//   - p : le worker pool
//
// Retour : le nombre de lignes.
func countHistory(t *testing.T, p *WorkerPool) int {
	t.Helper()
	n, err := p.Read(context.Background(), "count", func(ctx context.Context, db *sql.DB) (any, error) {
		var n int
		err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM historique").Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n.(int)
}

// TestNewWorkerPoolReaders vérifie que le nombre de lecteurs doit être entre 1 et 3.
//
// Paramètres :
//   - t : le test en cours
func TestNewWorkerPoolReaders(t *testing.T) {
	db := newTestDB(t)
	cases := []struct {
		name    string
		readers int
		wantErr bool
	}{
		{"zero reader", 0, true},
		{"one reader", 1, false},
		{"three readers", 3, false},
		{"four readers", 4, true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := NewWorkerPool(db, c.readers)
			if (err != nil) != c.wantErr {
				t.Fatalf("readers=%d: expected error %v, got %v", c.readers, c.wantErr, err)
			}
			if p != nil {
				p.Close()
			}
		})
	}
}

// TestWorkerPoolClose vérifie que Close ne bloque pas, peut être appelé deux fois et ne laisse aucune goroutine.
//
// Paramètres :
//   - t : le test en cours
func TestWorkerPoolClose(t *testing.T) {
	db := newTestDB(t)
	before := runtime.NumGoroutine()

	p, err := NewWorkerPool(db, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write(context.Background(), "insert", insertHistory); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		p.Close()
		p.Close() // un second appel ne doit pas paniquer
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close() is blocked")
	}

	// Les workers doivent tous être terminés.
	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			t.Fatalf("goroutine leak: %d before, %d after Close()", before, runtime.NumGoroutine())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestWorkerPoolTimeout vérifie qu'un job expiré à cause d'un worker lent renvoie ErrRequestTimeout et n'est pas exécuté.
//
// Paramètres :
//   - t : le test en cours
func TestWorkerPoolTimeout(t *testing.T) {
	db := newTestDB(t)
	p := newTestPool(t, db, 1, 200*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	var executed atomic.Bool
	_, err := p.Write(ctx, "slow", func(ctx context.Context, tx *sql.Tx) (any, error) {
		executed.Store(true)
		return nil, nil
	})
	if !errors.Is(err, models.ErrRequestTimeout) {
		t.Fatalf("expected %v, got %v", models.ErrRequestTimeout, err)
	}

	// Close attend le worker : le job expiré a alors été traité ou ignoré.
	p.Close()
	if executed.Load() {
		t.Fatal("expired job was executed")
	}
}

// TestWorkerPoolCanceledBeforeSubmit vérifie qu'un job dont le contexte est déjà annulé n'est pas écrit.
//
// Paramètres :
//   - t : le test en cours
func TestWorkerPoolCanceledBeforeSubmit(t *testing.T) {
	db := newTestDB(t)
	p := newTestPool(t, db, 1, 0)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := p.Write(ctx, "insert", insertHistory)
	if !errors.Is(err, models.ErrRequestTimeout) {
		t.Fatalf("expected %v, got %v", models.ErrRequestTimeout, err)
	}
	if n := countHistory(t, p); n != 0 {
		t.Fatalf("canceled job was written: %d rows", n)
	}
}

// TestWorkerPoolConcurrentWrites envoie 200 écritures en même temps et vérifie qu'elles sont toutes faites.
//
// Paramètres :
//   - t : le test en cours
func TestWorkerPoolConcurrentWrites(t *testing.T) {
	db := newTestDB(t)
	p := newTestPool(t, db, 3, 0)

	const n = 200
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := p.Write(ctx, "insert", insertHistory); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	if got := countHistory(t, p); got != n {
		t.Fatalf("expected %d rows, got %d", n, got)
	}
}

// TestWorkerPoolParallelReads vérifie que les 3 lecteurs travaillent vraiment en parallèle.
//
// Paramètres :
//   - t : le test en cours
func TestWorkerPoolParallelReads(t *testing.T) {
	db := newTestDB(t)
	const slowdown = 100 * time.Millisecond
	p := newTestPool(t, db, 3, slowdown)

	start := time.Now()
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Read(context.Background(), "ping", func(ctx context.Context, db *sql.DB) (any, error) {
				return nil, db.PingContext(ctx)
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	// En série, 3 lectures prendraient au moins 300 ms.
	if elapsed := time.Since(start); elapsed >= 3*slowdown {
		t.Fatalf("reads are not parallel: %v", elapsed)
	}
}

// TestWorkerPoolWriteRollback vérifie que la transaction est annulée après une erreur ou une panique.
//
// Paramètres :
//   - t : le test en cours
func TestWorkerPoolWriteRollback(t *testing.T) {
	errFail := errors.New("fail")
	cases := []struct {
		name    string
		fn      WriteFunc
		wantErr error
	}{
		{"error", func(ctx context.Context, tx *sql.Tx) (any, error) {
			insertHistory(ctx, tx)
			return nil, errFail
		}, errFail},
		{"panic", func(ctx context.Context, tx *sql.Tx) (any, error) {
			insertHistory(ctx, tx)
			panic("boom")
		}, models.ErrInternalServer},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := newTestDB(t)
			p := newTestPool(t, db, 1, 0)

			_, err := p.Write(context.Background(), c.name, c.fn)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("expected %v, got %v", c.wantErr, err)
			}
			// Le pool fonctionne encore et rien n'a été écrit.
			if n := countHistory(t, p); n != 0 {
				t.Fatalf("transaction was not rolled back: %d rows", n)
			}
		})
	}
}
