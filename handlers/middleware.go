/**
 * @file middleware.go
 * @author Bibiane Gagné-Caron
 * @brief Middlewares : récupération des paniques, timeout et identifiant de requête.
 */

package handlers

import (
	"context"
	"log"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync/atomic"
	"time"

	"Projet_Reseau/models"
)

// Type à part pour la clé du contexte (évite les conflits avec d'autres paquetages).
type contextKey int

const requestIDKey contextKey = iota

// Compteur atomique car plusieurs requêtes l'incrémentent en même temps.
var requestCounter atomic.Uint64

// Recover est un middleware qui répond "Internal server error" (500) si un handler panique.
//
// Ne couvre pas les goroutines lancées par le handler (historique).
//
// Paramètres :
//   - next : le handler suivant
//
// Retour : le handler avec la récupération des paniques.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			// net/http utilise cette panique pour couper la connexion, il faut la relancer.
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			log.Printf("panic: %v\n%s", rec, debug.Stack())
			writeError(w, "", models.ErrInternalServer)
		}()
		next.ServeHTTP(w, r)
	})
}

// Timeout est un middleware qui ajoute un délai au contexte de la requête.
//
// Paramètres :
//   - d : le délai
//
// Retour : le middleware.
func Timeout(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequestID est un middleware qui donne un identifiant unique à chaque requête et le met dans le contexte.
//
// Paramètres :
//   - next : le handler suivant
//
// Retour : le handler avec l'identifiant de requête.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := "req-" + strconv.FormatUint(requestCounter.Add(1), 10)
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

// RequestIDFrom lit l'identifiant de requête dans le contexte.
//
// Paramètres :
//   - ctx : le contexte
//
// Retour : l'identifiant, ou "" s'il n'y en a pas.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}
