/**
 * @file validation.go
 * @author Bibiane Gagné-Caron
 * @brief Validation d'une liste de codes de cartes.
 */

package utils

import (
	"Projet_Reseau/models"
	"strings"
)

// ParseCodes lit une liste de codes séparés par des virgules.
//
// Refuse une liste vide, un code invalide et les doublons.
//
// Paramètres :
//   - s : la liste de codes
//
// Retour : les codes en majuscules, ou une erreur.
func ParseCodes(s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return nil, models.ErrInvalidParameter
	}

	var parts = strings.Split(s, ",")

	validCodes := make([]string, 0, len(parts))
	seenCodes := make(map[string]bool, len(parts))

	for _, part := range parts {
		card, err := CardFromCode(part, "")
		if err != nil {
			return nil, err
		}

		if seenCodes[card.Code] {
			return nil, models.ErrDuplicateCardsInRequest
		}
		seenCodes[card.Code] = true
		validCodes = append(validCodes, card.Code)
	}

	return validCodes, nil
}
