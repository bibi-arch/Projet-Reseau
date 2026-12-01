/**
 * @file params.go
 * @author Bibiane Gagné-Caron
 * @brief Lecture des paramètres de la requête (entiers, booléens, listes de cartes).
 */

package utils

import (
	"net/url"
	"strconv"

	"Projet_Reseau/models"
)

// IntParam lit un paramètre entier optionnel compris entre lo et hi.
//
// Paramètres :
//   - q : les paramètres de la requête
//   - name : nom du paramètre
//   - def : valeur par défaut
//   - lo : minimum
//   - hi : maximum
//
// Retour : la valeur, ou ErrInvalidParameter / ErrParameterOutOfRange.
func IntParam(q url.Values, name string, def, lo, hi int) (int, error) {
	s := q.Get(name)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, models.ErrInvalidParameter
	}
	if n < lo || n > hi {
		return 0, models.ErrParameterOutOfRange
	}
	return n, nil
}

// BoolParam lit un paramètre booléen optionnel ("true", "false", "1", "0"...).
//
// Paramètres :
//   - q : les paramètres de la requête
//   - name : nom du paramètre
//   - def : valeur par défaut
//
// Retour : la valeur, ou ErrInvalidParameter.
func BoolParam(q url.Values, name string, def bool) (bool, error) {
	s := q.Get(name)
	if s == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, models.ErrInvalidParameter
	}
	return b, nil
}

// CardsParam lit une liste de codes de cartes.
//
// Paramètres :
//   - q : les paramètres de la requête
//   - name : nom du paramètre
//   - required : true si le paramètre est obligatoire
//
// Retour : les codes (nil si absent et optionnel), ou une erreur.
func CardsParam(q url.Values, name string, required bool) ([]string, error) {
	if !q.Has(name) {
		if required {
			return nil, models.ErrInvalidParameter
		}
		return nil, nil
	}
	return ParseCodes(q.Get(name))
}
