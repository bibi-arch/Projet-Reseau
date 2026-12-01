/**
 * @file card.go
 * @author Bibiane Gagné-Caron
 * @brief Structure d'une carte.
 */

package models

type Card struct {
	Code  string `json:"code"`
	Image string `json:"image"`
	Value string `json:"value"`
	Suit  string `json:"suit"`
}
