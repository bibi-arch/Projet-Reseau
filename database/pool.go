/**
 * @file pool.go
 * @author Bibiane Gagné-Caron
 * @brief Pool de workers pour SQLite : 1 à 3 lecteurs et un seul écrivain.
 */

package database

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	"Projet_Reseau/models"
)

const queueSize = 64

// ReadFunc est une lecture exécutée par un worker lecteur.
type ReadFunc func(ctx context.Context, db *sql.DB) (any, error)

// WriteFunc est une opération d'écriture complète, exécutée dans une seule transaction.
type WriteFunc func(ctx context.Context, tx *sql.Tx) (any, error)

type DBRequest struct {
	Operation string
	// Contexte de la requête, pour que le worker sache si le délai est dépassé.
	Ctx   context.Context
	Read  ReadFunc
	Write WriteFunc
	// Tampon de 1 pour que le worker ne bloque pas si le handler est parti.
	Response chan DBResponse
}

type DBResponse struct {
	Data  any
	Error error
}

type WorkerPool struct {
	reads     chan DBRequest
	writes    chan DBRequest
	readers   int
	db        *sql.DB
	wg        sync.WaitGroup
	closeOnce sync.Once
	// Utilisé seulement dans les tests pour simuler un worker lent.
	slowdown time.Duration
}

// NewWorkerPool démarre 1 à 3 workers lecteurs et un seul worker écrivain.
//
// Paramètres :
//   - db : la base SQLite
//   - readers : nombre de workers lecteurs (1 à 3)
//
// Retour : le pool, ou une erreur si readers n'est pas entre 1 et 3.
func NewWorkerPool(db *sql.DB, readers int) (*WorkerPool, error) {
	return newWorkerPool(db, readers, 0)
}

// newWorkerPool fait comme NewWorkerPool, mais avec un délai avant chaque job (pour les tests).
//
// Paramètres :
//   - db : la base SQLite
//   - readers : nombre de workers lecteurs (1 à 3)
//   - slowdown : délai ajouté avant chaque job (0 en temps normal)
//
// Retour : le pool, ou une erreur si readers n'est pas entre 1 et 3.
func newWorkerPool(db *sql.DB, readers int, slowdown time.Duration) (*WorkerPool, error) {
	if readers < 1 || readers > 3 {
		return nil, fmt.Errorf("readers must be between 1 and 3, got %d", readers)
	}

	p := &WorkerPool{
		reads:    make(chan DBRequest, queueSize),
		writes:   make(chan DBRequest, queueSize),
		readers:  readers,
		db:       db,
		slowdown: slowdown,
	}

	p.wg.Add(readers + 1)
	for range readers {
		go p.worker(p.reads)
	}
	// Un seul écrivain : SQLite n'accepte qu'une écriture à la fois.
	go p.worker(p.writes)

	return p, nil
}

// Read exécute fn sur un worker lecteur et attend le résultat.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - operation : nom de l'opération
//   - fn : la lecture à exécuter
//
// Retour : le résultat de fn, ou une erreur.
func (p *WorkerPool) Read(ctx context.Context, operation string, fn ReadFunc) (any, error) {
	return p.submit(p.reads, DBRequest{Operation: operation, Ctx: ctx, Read: fn})
}

// Write exécute fn dans une transaction sur le worker écrivain et attend le résultat.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - operation : nom de l'opération
//   - fn : l'écriture à exécuter
//
// Retour : le résultat de fn, ou une erreur.
func (p *WorkerPool) Write(ctx context.Context, operation string, fn WriteFunc) (any, error) {
	return p.submit(p.writes, DBRequest{Operation: operation, Ctx: ctx, Write: fn})
}

// submit envoie le job dans le channel puis attend sa réponse, ou la fin du délai.
//
// Ne pas appeler après Close(), sinon on envoie sur un channel fermé et ça panique.
//
// Paramètres :
//   - queue : le channel des lectures ou des écritures
//   - req : le job à envoyer
//
// Retour : le résultat du job, ou ErrRequestTimeout si le délai est dépassé.
func (p *WorkerPool) submit(queue chan<- DBRequest, req DBRequest) (any, error) {
	req.Response = make(chan DBResponse, 1)

	select {
	case queue <- req:
	case <-req.Ctx.Done():
		return nil, models.ErrRequestTimeout
	}

	select {
	case resp := <-req.Response:
		return resp.Data, resp.Error
	case <-req.Ctx.Done():
		return nil, models.ErrRequestTimeout
	}
}

// worker est la boucle d'un worker : exécute les jobs du channel jusqu'à ce qu'il soit fermé.
//
// Paramètres :
//   - queue : le channel à lire
func (p *WorkerPool) worker(queue <-chan DBRequest) {
	defer p.wg.Done()
	for req := range queue {
		req.Response <- p.execute(req)
	}
}

// execute exécute un job et transforme les erreurs pour l'API.
//
// Un job dont le contexte est déjà expiré n'est pas exécuté.
//
// Paramètres :
//   - req : le job
//
// Retour : la réponse à envoyer au handler.
func (p *WorkerPool) execute(req DBRequest) (resp DBResponse) {
	// On récupère les paniques ici, sinon tout le serveur plante.
	defer func() {
		if r := recover(); r != nil {
			resp = DBResponse{Error: fmt.Errorf("%w: panic in %s: %v", models.ErrInternalServer, req.Operation, r)}
		}
	}()

	if p.slowdown > 0 {
		time.Sleep(p.slowdown)
	}

	// Job expiré (délai dépassé ou client parti) : on ne l'exécute pas.
	if req.Ctx.Err() != nil {
		return DBResponse{Error: models.ErrRequestTimeout}
	}

	if req.Write != nil {
		resp = p.executeWrite(req)
	} else {
		data, err := req.Read(req.Ctx, p.db)
		resp = DBResponse{Data: data, Error: err}
	}

	switch {
	case resp.Error == nil:
	// Contexte expiré pendant la requête SQL.
	case req.Ctx.Err() != nil:
		resp.Error = models.ErrRequestTimeout
	// Erreur brute de database/sql : l'API répond "Database error".
	case !models.IsAPIError(resp.Error):
		resp.Error = fmt.Errorf("%w: %w", models.ErrDatabase, resp.Error)
	}
	return resp
}

// executeWrite exécute un job d'écriture entre BeginTx et Commit.
//
// Paramètres :
//   - req : le job
//
// Retour : la réponse du job.
func (p *WorkerPool) executeWrite(req DBRequest) DBResponse {
	tx, err := p.db.BeginTx(req.Ctx, nil)
	if err != nil {
		return DBResponse{Error: fmt.Errorf("%w: %w", models.ErrDatabase, err)}
	}
	// Rollback s'il y a une erreur (ne fait rien si le Commit a marché).
	defer tx.Rollback()

	data, err := req.Write(req.Ctx, tx)
	if err != nil {
		return DBResponse{Error: err}
	}
	if err := tx.Commit(); err != nil {
		return DBResponse{Error: fmt.Errorf("%w: %w", models.ErrDatabase, err)}
	}
	return DBResponse{Data: data}
}

// Close ferme les channels et attend la fin de tous les workers.
//
// Il faut attendre la fin des goroutines d'historique avant de l'appeler.
func (p *WorkerPool) Close() {
	p.closeOnce.Do(func() {
		close(p.reads)
		close(p.writes)
	})
	p.wg.Wait()
}
