/**
 * @file operations.go
 * @author Bibiane Gagné-Caron
 * @brief Noms des opérations, état d'un deck et façons de piger dans une pile.
 */

package models

// Noms des opérations, repris dans l'historique.
const (
	OpNewDeck     = "new_deck"
	OpNewDeckDraw = "new_deck_draw"
	OpShuffle     = "shuffle"
	OpDraw        = "draw"
	OpReturn      = "return"
	OpPileAdd     = "pile_add"
	OpPileList    = "pile_list"
	OpPileShuffle = "pile_shuffle"
	OpPileDraw    = "pile_draw"
	OpPileReturn  = "pile_return"
	OpHistory     = "history"
)

// DeckState est le résultat d'une opération sur un deck.
type DeckState struct {
	DeckID    string
	DeckCount int
	Shuffled  bool
	Remaining int
	Cards     []Card
	Piles     map[string]PileInfo
}

// Endroit d'où piger dans une pile.
type PileDrawMode int

const (
	DrawTop PileDrawMode = iota
	DrawBottom
	DrawRandom
)
