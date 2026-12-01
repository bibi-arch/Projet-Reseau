/**
 * @file handler.go
 * @author Bibiane Gagné-Caron
 * @brief Configuration du serveur et déclaration des routes.
 */

package handlers

import (
	"io/fs"
	"net/http"
	"os"
	"sync"
	"time"

	"Projet_Reseau/database"
)

const (
	maxDeckCount   = 20
	maxCards       = maxDeckCount * 54
	maxPileName    = 100
	defaultTimeout = 2 * time.Second
	historyTimeout = 5 * time.Second
)

// Config regroupe les réglages du serveur.
type Config struct {
	BaseURL   string        // préfixe des URL d'images, ex. http://localhost:8080
	Timeout   time.Duration // délai par requête (2 s par défaut)
	StaticDir string        // dossier des images SVG
}

type Handler struct {
	pool   *database.WorkerPool
	cache  *database.DeckCache
	cfg    Config
	images fs.FS
	// Pour attendre les goroutines d'historique avant de fermer le pool.
	history sync.WaitGroup
}

// New crée le Handler avec le pool, le cache et la configuration.
//
// Paramètres :
//   - pool : le worker pool
//   - cache : le cache des decks
//   - cfg : la configuration du serveur
//
// Retour : le Handler.
func New(pool *database.WorkerPool, cache *database.DeckCache, cfg Config) *Handler {
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &Handler{pool: pool, cache: cache, cfg: cfg, images: os.DirFS(cfg.StaticDir)}
}

// Routes déclare toutes les routes et ajoute les middlewares dans l'ordre de l'énoncé.
//
// Retour : le routeur avec ses middlewares.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/deck/new/{$}", h.newDeck(false))
	mux.HandleFunc("GET /api/deck/new/shuffle/{$}", h.newDeck(true))
	mux.HandleFunc("GET /api/deck/new/draw/{$}", h.newDeckDraw)
	mux.HandleFunc("GET /api/deck/{deck_id}/shuffle/{$}", h.shuffle)
	mux.HandleFunc("GET /api/deck/{deck_id}/draw/{$}", h.draw)
	mux.HandleFunc("GET /api/deck/{deck_id}/return/{$}", h.returnToDeck)

	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/add/{$}", h.pileAdd)
	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/list/{$}", h.pileList)
	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/shuffle/{$}", h.pileShuffle)
	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/draw/{$}", h.pileDraw(drawTop))
	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/draw/top/{$}", h.pileDraw(drawTop))
	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/draw/bottom/{$}", h.pileDraw(drawBottom))
	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/draw/random/{$}", h.pileDraw(drawRandom))
	mux.HandleFunc("GET /api/deck/{deck_id}/pile/{pile_name}/return/{$}", h.pileReturn)

	mux.HandleFunc("GET /static/img/{file}", h.image)

	return Recover(Timeout(h.cfg.Timeout)(RequestID(mux)))
}

// Wait attend la fin des goroutines d'historique.
//
// À appeler avant pool.Close(), sinon une goroutine pourrait envoyer sur un channel fermé.
func (h *Handler) Wait() {
	h.history.Wait()
}
