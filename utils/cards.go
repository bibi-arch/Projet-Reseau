package utils

import (
	"fmt"
	"strings"

	"Projet_Reseau/models"
)

var valeurs = map[string]string{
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

var couleurs = map[string]string{
	"S": "PIQUE",
	"H": "COEUR",
	"D": "CARREAU",
	"C": "TREFLE",
}

var jokers = map[string]models.Card{
	"X1": {Code: "X1", Value: "JOKER", Suit: "NOIR"},
	"X2": {Code: "X2", Value: "JOKER", Suit: "ROUGE"},
}

func CardFromCode(code, baseURL string) (models.Card, error) {
	code = strings.ToUpper(strings.TrimSpace(code))

	if j, ok := jokers[code]; ok {
		j.Image = imageURL(baseURL, code)
		return j, nil
	}

	if len(code) < 2 || len(code) > 3 {
		return models.Card{}, models.ErrInvalidCardCode
	}

	valeur, couleur := code[:len(code)-1], code[len(code)-1:]

	v, okV := valeurs[valeur]
	c, okC := couleurs[couleur]
	if !okV || !okC {
		return models.Card{}, models.ErrInvalidCardCode
	}

	return models.Card{
		Code:  code,
		Value: v,
		Suit:  c,
		Image: imageURL(baseURL, code),
	}, nil
}

func imageURL(baseURL, code string) string {
	return fmt.Sprintf("%s/static/img/%s.svg", baseURL, code)
}

var ordreValeurs = []string{"A", "2", "3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K"}
var ordreCouleurs = []string{"S", "D", "C", "H"}

func NouvelOrdre(deckCount int, jokers bool) []string {
	var codes []string

	for range deckCount {
		for _, valeur := range ordreValeurs {
			for _, couleur := range ordreCouleurs {
				codes = append(codes, fmt.Sprintf("%s%s", valeur, couleur))
			}
		}
		if jokers {
			codes = append(codes, "X1", "X2")
		}
	}
	return codes
}
