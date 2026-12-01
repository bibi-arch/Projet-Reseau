/**
 * @file main.go
 * @author Bibiane Gagné-Caron
 * @brief Point d'entrée : lecture des options, démarrage du serveur et arrêt propre.
 */

package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"Projet_Reseau/database"
	"Projet_Reseau/handlers"
)

// main lit les options de la ligne de commande et démarre le serveur.
func main() {
	addr := flag.String("addr", ":8080", "adresse d'écoute")
	baseURL := flag.String("base-url", "http://localhost:8080", "préfixe des URL d'images")
	dbPath := flag.String("db", "deck.db", "fichier SQLite")
	readers := flag.Int("readers", 3, "nombre de workers lecteurs (1 à 3)")
	timeout := flag.Duration("timeout", 2*time.Second, "délai par requête")
	staticDir := flag.String("static", "static/img/SVG", "dossier des images SVG")
	flag.Parse()

	if err := run(*addr, *baseURL, *dbPath, *readers, *timeout, *staticDir); err != nil {
		log.Fatal(err)
	}
}

// run ouvre la base, démarre le pool et le serveur, puis arrête tout proprement avec Ctrl+C.
//
// Paramètres :
//   - addr : adresse d'écoute
//   - baseURL : début des URL d'images
//   - dbPath : fichier SQLite
//   - readers : nombre de workers lecteurs
//   - timeout : délai par requête
//   - staticDir : dossier des images SVG
//
// Retour : une erreur si le démarrage échoue.
func run(addr, baseURL, dbPath string, readers int, timeout time.Duration, staticDir string) error {
	db, err := database.InitDB(dbPath, readers)
	if err != nil {
		return err
	}
	defer db.Close()

	pool, err := database.NewWorkerPool(db, readers)
	if err != nil {
		return err
	}
	defer pool.Close()

	cache := database.NewDeckCache()
	if err := cache.Load(context.Background(), pool); err != nil {
		return err
	}

	h := handlers.New(pool, cache, handlers.Config{BaseURL: baseURL, Timeout: timeout, StaticDir: staticDir})
	// Les defer s'exécutent à l'envers : serveur, historique, pool, base.
	defer h.Wait()

	server := &http.Server{Addr: addr, Handler: h.Routes(), ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Printf("serveur démarré sur %s (%d lecteurs, délai %s)", addr, readers, timeout)
		errCh <- server.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Print("arrêt demandé")
	}

	// Attend que les requêtes en cours soient finies.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}
