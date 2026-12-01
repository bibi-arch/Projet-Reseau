/**
 * @file cards.go
 * @author Bibiane Gagné-Caron
 * @brief Conversion des codes de cartes (valeurs et couleurs en français) et ordre d'un deck neuf.
 */

package utils

import (
	"fmt"
	"strings"

	"Projet_Reseau/models"
)

var values = map[string]string{
	"A":  "AS",
	"2":  "2",
	"3":  "3",
	"4":  "4",
	"5":  "5",
	"6":  "6",
	"7":  "7",
	"8":  "8",
	"9":  "9",
	"10": "10",
	"J":  "VALET",
	"Q":  "REINE",
	"K":  "ROI",
}

var suits = map[string]string{
	"S": "PIQUE",
	"H": "COEUR",
	"D": "CARREAU",
	"C": "TREFLE",
}

var jokers = map[string]models.Card{
	"X1": {Code: "X1", Value: "JOKER", Suit: "NOIR"},
	"X2": {Code: "X2", Value: "JOKER", Suit: "ROUGE"},
}

// CardFromCode convertit un code de carte (ex. "AS", "10H", "X1") en carte avec sa valeur et sa couleur en français.
//
// Le code peut être en minuscules et avoir des espaces autour.
//
// Paramètres :
//   - code : le code de la carte
//   - baseURL : début de l'URL de l'image
//
// Retour : la carte, ou ErrInvalidCardCode.
func CardFromCode(code, baseURL string) (models.Card, error) {
	code = strings.ToUpper(strings.TrimSpace(code))

	if j, ok := jokers[code]; ok {
		j.Image = ImageURL(baseURL, code)
		return j, nil
	}

	if len(code) < 2 || len(code) > 3 {
		return models.Card{}, models.ErrInvalidCardCode
	}

	value, suit := code[:len(code)-1], code[len(code)-1:]

	v, okV := values[value]
	c, okC := suits[suit]
	if !okV || !okC {
		return models.Card{}, models.ErrInvalidCardCode
	}

	return models.Card{
		Code:  code,
		Value: v,
		Suit:  c,
		Image: ImageURL(baseURL, code),
	}, nil
}

// ImageURL donne l'adresse de l'image SVG d'une carte.
//
// Paramètres :
//   - baseURL : début de l'URL
//   - code : le code de la carte
//
// Retour : l'URL de l'image.
func ImageURL(baseURL, code string) string {
	return fmt.Sprintf("%s/static/img/%s.svg", baseURL, code)
}

var valueOrder = []string{"A", "2", "3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K"}
var suitOrder = []string{"S", "D", "C", "H"}

// NewOrder donne l'ordre d'un deck neuf : pique, carreau, trèfle, coeur, de l'as au roi.
//
// Les jokers sont ajoutés à la fin de chaque paquet.
//
// Paramètres :
//   - deckCount : nombre de paquets
//   - jokers : true pour ajouter les jokers
//
// Retour : les codes des cartes dans l'ordre.
func NewOrder(deckCount int, jokers bool) []string {
	var codes []string

	for range deckCount {
		for _, suit := range suitOrder {
			for _, value := range valueOrder {
				codes = append(codes, value+suit)
			}
		}
		if jokers {
			codes = append(codes, "X1", "X2")
		}
	}
	return codes
}
