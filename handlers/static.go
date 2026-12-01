/**
 * @file static.go
 * @author Bibiane Gagné-Caron
 * @brief Envoi des images SVG des cartes.
 */

package handlers

import (
	"net/http"
	"strings"
)

// image est le handler de /static/img/{CODE}.svg. Seules les images SVG sont servies.
//
// Paramètres :
//   - w : la réponse HTTP
//   - r : la requête HTTP
func (h *Handler) image(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !strings.HasSuffix(name, ".svg") || strings.ContainsAny(name, `/\`) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	// os.DirFS empêche de sortir du dossier avec "..".
	http.ServeFileFS(w, r, h.images, name)
}
