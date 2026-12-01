/**
 * @file id.go
 * @author Bibiane Gagné-Caron
 * @brief Génération des identifiants de deck.
 */

package utils

import "math/rand/v2"

const idChars = "abcdefghijklmnopqrstuvwxyz0123456789"

// NewDeckID génère un identifiant de 12 lettres et chiffres.
//
// L'unicité est vérifiée dans la base.
//
// Retour : l'identifiant.
func NewDeckID() string {
	b := make([]byte, 12)
	for i := range b {
		b[i] = idChars[rand.IntN(len(idChars))]
	}
	return string(b)
}
