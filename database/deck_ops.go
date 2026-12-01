/**
 * @file deck_ops.go
 * @author Bibiane Gagné-Caron
 * @brief Opérations sur les decks : création, pige, mélange et retour des cartes.
 */

package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"

	"Projet_Reseau/models"
	"Projet_Reseau/utils"
)

// Maximum de lignes par requête (SQLite limite le nombre de paramètres).
const maxRowsPerStatement = 500

// querier est satisfait par *sql.DB et *sql.Tx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NewDeckOptions décrit le deck à créer.
type NewDeckOptions struct {
	DeckCount int
	Jokers    bool
	Cards     []string // deck partiel : remplace DeckCount et Jokers
	Shuffle   bool
	Draw      int // cartes à piger dans la même transaction (/new/draw/)
}

// stateFunc est une opération d'écriture qui renvoie l'état du deck.
type stateFunc func(ctx context.Context, tx *sql.Tx) (models.DeckState, error)

// writeState exécute fn comme un seul job d'écriture, donc dans une seule transaction.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - operation : nom de l'opération
//   - fn : l'opération à exécuter
//
// Retour : l'état du deck après l'opération, ou une erreur.
func (p *WorkerPool) writeState(ctx context.Context, operation string, fn stateFunc) (models.DeckState, error) {
	data, err := p.Write(ctx, operation, func(ctx context.Context, tx *sql.Tx) (any, error) {
		return fn(ctx, tx)
	})
	if err != nil {
		return models.DeckState{}, err
	}
	return data.(models.DeckState), nil
}

// NewDeck crée un deck et, si demandé, pige des cartes dans la même transaction.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - opts : les options du deck à créer
//
// Retour : l'état du deck après l'opération, ou une erreur.
func (p *WorkerPool) NewDeck(ctx context.Context, opts NewDeckOptions) (models.DeckState, error) {
	return p.writeState(ctx, models.OpNewDeck, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		deckCount, codes := opts.DeckCount, opts.Cards
		if codes == nil {
			codes = utils.NewOrder(deckCount, opts.Jokers)
		} else {
			deckCount = 1
			codes = append([]string(nil), codes...)
		}
		// On mélange seulement ici, ensuite l'ordre est sauvegardé dans position.
		if opts.Shuffle {
			rand.Shuffle(len(codes), func(i, j int) { codes[i], codes[j] = codes[j], codes[i] })
		}

		id, err := newDeckID(ctx, tx)
		if err != nil {
			return models.DeckState{}, err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO decks (id, deck_count, shuffled, jokers_enabled) VALUES (?, ?, ?, ?)",
			id, deckCount, opts.Shuffle, opts.Jokers)
		if err != nil {
			return models.DeckState{}, err
		}
		if err := insertCards(ctx, tx, id, codes); err != nil {
			return models.DeckState{}, err
		}

		state := models.DeckState{DeckID: id, DeckCount: deckCount, Shuffled: opts.Shuffle, Remaining: len(codes)}
		if opts.Draw > 0 {
			state.Cards, state.Remaining, err = drawCards(ctx, tx, id, opts.Draw)
			if err != nil {
				return models.DeckState{}, err
			}
		}
		return state, nil
	})
}

// Draw pige count cartes du dessus du deck.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - count : nombre de cartes à piger
//
// Retour : l'état du deck avec les cartes pigées, ou une erreur.
func (p *WorkerPool) Draw(ctx context.Context, deckID string, count int) (models.DeckState, error) {
	return p.writeState(ctx, models.OpDraw, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		if _, err := deckShuffled(ctx, tx, deckID); err != nil {
			return models.DeckState{}, err
		}
		cards, rem, err := drawCards(ctx, tx, deckID, count)
		if err != nil {
			return models.DeckState{}, err
		}
		return models.DeckState{DeckID: deckID, Remaining: rem, Cards: cards}, nil
	})
}

// Shuffle mélange le deck.
//
// Sans remainingOnly, les cartes pigées et celles des piles retournent d'abord dans le deck.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - remainingOnly : true pour mélanger seulement les cartes encore dans le deck
//
// Retour : l'état du deck après l'opération, ou une erreur.
func (p *WorkerPool) Shuffle(ctx context.Context, deckID string, remainingOnly bool) (models.DeckState, error) {
	return p.writeState(ctx, models.OpShuffle, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		if _, err := deckShuffled(ctx, tx, deckID); err != nil {
			return models.DeckState{}, err
		}
		if !remainingOnly {
			if _, err := tx.ExecContext(ctx, "DELETE FROM pile_cards WHERE pile_id IN (SELECT id FROM piles WHERE deck_id = ?)", deckID); err != nil {
				return models.DeckState{}, err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE cards SET state = 'deck' WHERE deck_id = ? AND state = 'drawn'", deckID); err != nil {
				return models.DeckState{}, err
			}
		}

		rows, err := tx.QueryContext(ctx, "SELECT id, position FROM cards WHERE deck_id = ? AND state = 'deck'", deckID)
		if err != nil {
			return models.DeckState{}, err
		}
		ids, positions, err := scanIDPositions(rows)
		if err != nil {
			return models.DeckState{}, err
		}
		// On permute les positions existantes : le nouvel ordre est enregistré.
		rand.Shuffle(len(positions), func(i, j int) { positions[i], positions[j] = positions[j], positions[i] })
		if err := setPositions(ctx, tx, cardPositions, ids, positions); err != nil {
			return models.DeckState{}, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE decks SET shuffled = 1 WHERE id = ?", deckID); err != nil {
			return models.DeckState{}, err
		}
		return models.DeckState{DeckID: deckID, Shuffled: true, Remaining: len(ids)}, nil
	})
}

// ReturnToDeck remet sous le deck les cartes pigées qui ne sont pas dans une pile, ou seulement celles de codes.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - codes : codes des cartes à retourner (nil pour toutes les cartes en main)
//
// Retour : l'état du deck après l'opération, ou une erreur.
func (p *WorkerPool) ReturnToDeck(ctx context.Context, deckID string, codes []string) (models.DeckState, error) {
	return p.writeState(ctx, models.OpReturn, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		shuffled, err := deckShuffled(ctx, tx, deckID)
		if err != nil {
			return models.DeckState{}, err
		}

		var ids []int64
		if codes == nil {
			rows, err := tx.QueryContext(ctx, `
				SELECT c.id FROM cards c
				WHERE c.deck_id = ? AND c.state = 'drawn'
				  AND NOT EXISTS (SELECT 1 FROM pile_cards pc WHERE pc.card_id = c.id)
				ORDER BY c.position`, deckID)
			if err != nil {
				return models.DeckState{}, err
			}
			if ids, err = scanIDs(rows); err != nil {
				return models.DeckState{}, err
			}
		} else {
			for _, code := range codes {
				id, err := drawnCard(ctx, tx, deckID, code)
				if err != nil {
					return models.DeckState{}, err
				}
				ids = append(ids, id)
			}
		}

		if err := returnCards(ctx, tx, deckID, ids); err != nil {
			return models.DeckState{}, err
		}
		rem, err := remaining(ctx, tx, deckID)
		if err != nil {
			return models.DeckState{}, err
		}
		return models.DeckState{DeckID: deckID, Shuffled: shuffled, Remaining: rem}, nil
	})
}

// newDeckID génère des identifiants jusqu'à en trouver un qui n'existe pas dans la base.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - tx : la transaction en cours
//
// Retour : un identifiant libre, ou une erreur.
func newDeckID(ctx context.Context, tx *sql.Tx) (string, error) {
	for {
		id := utils.NewDeckID()
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM decks WHERE id = ?)", id).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return id, nil
		}
	}
}

// insertCards insère les cartes du deck dans l'ordre donné, 500 par requête au maximum.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - tx : la transaction en cours
//   - deckID : identifiant du deck
//   - codes : codes des cartes, dans l'ordre du deck
//
// Retour : une erreur si l'opération échoue, sinon nil.
func insertCards(ctx context.Context, tx *sql.Tx, deckID string, codes []string) error {
	for start := 0; start < len(codes); start += maxRowsPerStatement {
		end := min(start+maxRowsPerStatement, len(codes))
		var query strings.Builder
		query.WriteString("INSERT INTO cards (deck_id, code, value, suit, position) VALUES ")
		args := make([]any, 0, (end-start)*5)
		for i := start; i < end; i++ {
			card, err := utils.CardFromCode(codes[i], "")
			if err != nil {
				return err
			}
			if i > start {
				query.WriteString(", ")
			}
			query.WriteString("(?, ?, ?, ?, ?)")
			args = append(args, deckID, card.Code, card.Value, card.Suit, i+1)
		}
		if _, err := tx.ExecContext(ctx, query.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// deckShuffled vérifie que le deck existe et indique s'il a été mélangé.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - q : la base ou la transaction
//   - deckID : identifiant du deck
//
// Retour : true si le deck a été mélangé, ou ErrDeckNotFound.
func deckShuffled(ctx context.Context, q querier, deckID string) (bool, error) {
	var shuffled bool
	err := q.QueryRowContext(ctx, "SELECT shuffled FROM decks WHERE id = ?", deckID).Scan(&shuffled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, models.ErrDeckNotFound
	}
	return shuffled, err
}

// remaining compte les cartes encore dans le deck.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - q : la base ou la transaction
//   - deckID : identifiant du deck
//
// Retour : le nombre de cartes restantes, ou une erreur.
func remaining(ctx context.Context, q querier, deckID string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM cards WHERE deck_id = ? AND state = 'deck'", deckID).Scan(&n)
	return n, err
}

// drawCards pige count cartes du dessus du deck (les plus petites positions).
//
// S'il n'y a pas assez de cartes, rien n'est pigé.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - tx : la transaction en cours
//   - deckID : identifiant du deck
//   - count : nombre de cartes à piger
//
// Retour : les cartes pigées, le nombre de cartes restantes, ou une erreur.
func drawCards(ctx context.Context, tx *sql.Tx, deckID string, count int) ([]models.Card, int, error) {
	rem, err := remaining(ctx, tx, deckID)
	if err != nil {
		return nil, 0, err
	}
	if rem == 0 {
		return nil, 0, models.ErrDeckEmpty
	}
	if count > rem {
		return nil, 0, models.ErrNotEnoughCards
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, code, value, suit FROM cards
		WHERE deck_id = ? AND state = 'deck'
		ORDER BY position LIMIT ?`, deckID, count)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	ids := make([]int64, 0, count)
	cards := make([]models.Card, 0, count)
	for rows.Next() {
		var id int64
		var c models.Card
		if err := rows.Scan(&id, &c.Code, &c.Value, &c.Suit); err != nil {
			return nil, 0, err
		}
		ids = append(ids, id)
		cards = append(cards, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	query := "UPDATE cards SET state = 'drawn' WHERE id IN (" + placeholders(len(ids)) + ")"
	if _, err := tx.ExecContext(ctx, query, idArgs(ids)...); err != nil {
		return nil, 0, err
	}
	return cards, rem - count, nil
}

// drawnCard trouve une carte pigée (dans une pile ou non) avec ce code.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - tx : la transaction en cours
//   - deckID : identifiant du deck
//   - code : code de la carte
//
// Retour : l'id de la carte, ou une erreur si elle n'existe pas ou n'a pas été pigée.
func drawnCard(ctx context.Context, tx *sql.Tx, deckID, code string) (int64, error) {
	var id int64
	var state string
	// Les cartes pigées d'abord : utile pour les decks multiples où un code existe plusieurs fois.
	err := tx.QueryRowContext(ctx, `
		SELECT id, state FROM cards
		WHERE deck_id = ? AND code = ?
		ORDER BY state = 'deck', id LIMIT 1`, deckID, code).Scan(&id, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%w: %s", models.ErrCardNotFoundInDeck, code)
	}
	if err != nil {
		return 0, err
	}
	if state == "deck" {
		return 0, fmt.Errorf("%w: card %s has not been drawn", models.ErrInvalidParameter, code)
	}
	return id, nil
}

// returnCards retire les cartes de leur pile et les remet sous le deck, dans l'ordre donné.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - tx : la transaction en cours
//   - deckID : identifiant du deck
//   - ids : id des cartes à retourner
//
// Retour : une erreur si l'opération échoue, sinon nil.
func returnCards(ctx context.Context, tx *sql.Tx, deckID string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	in := placeholders(len(ids))
	if _, err := tx.ExecContext(ctx, "DELETE FROM pile_cards WHERE card_id IN ("+in+")", idArgs(ids)...); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE cards SET state = 'deck' WHERE id IN ("+in+")", idArgs(ids)...); err != nil {
		return err
	}

	var bottom int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(position), 0) FROM cards WHERE deck_id = ?", deckID).Scan(&bottom); err != nil {
		return err
	}
	positions := make([]int, len(ids))
	for i := range positions {
		positions[i] = bottom + 1 + i
	}
	return setPositions(ctx, tx, cardPositions, ids, positions)
}

// positionsQuery contient le début et la fin du UPDATE des positions.
type positionsQuery struct {
	before, after string
}

var (
	cardPositions = positionsQuery{
		before: "UPDATE cards SET position = v.column2 FROM (VALUES ",
		after:  ") AS v WHERE cards.id = v.column1",
	}
	pileCardPositions = positionsQuery{
		before: "UPDATE pile_cards SET position = v.column2 FROM (VALUES ",
		after:  ") AS v WHERE pile_cards.id = v.column1",
	}
)

// setPositions met à jour les positions avec une requête par paquet de 500 lignes.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - tx : la transaction en cours
//   - q : la requête UPDATE à utiliser (cartes ou cartes de pile)
//   - ids : id des lignes à modifier
//   - positions : nouvelles positions, dans le même ordre que ids
//
// Retour : une erreur si l'opération échoue, sinon nil.
func setPositions(ctx context.Context, tx *sql.Tx, q positionsQuery, ids []int64, positions []int) error {
	for start := 0; start < len(ids); start += maxRowsPerStatement {
		end := min(start+maxRowsPerStatement, len(ids))
		var query strings.Builder
		query.WriteString(q.before)
		args := make([]any, 0, (end-start)*2)
		for i := start; i < end; i++ {
			if i > start {
				query.WriteString(", ")
			}
			query.WriteString("(?, ?)")
			args = append(args, ids[i], positions[i])
		}
		query.WriteString(q.after)
		if _, err := tx.ExecContext(ctx, query.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// placeholders renvoie "?, ?, ?" (n fois) pour les requêtes avec IN.
//
// Paramètres :
//   - n : nombre de ?
//
// Retour : les ? séparés par des virgules.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// idArgs convertit une liste d'id en arguments pour ExecContext.
//
// Paramètres :
//   - ids : les id
//
// Retour : les id dans un []any.
func idArgs(ids []int64) []any {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return args
}

// scanIDs lit une colonne d'id et ferme rows.
//
// Paramètres :
//   - rows : le résultat de la requête
//
// Retour : les id lus, ou une erreur.
func scanIDs(rows *sql.Rows) ([]int64, error) {
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// scanIDPositions lit les colonnes id et position et ferme rows.
//
// Paramètres :
//   - rows : le résultat de la requête
//
// Retour : les id et les positions lus, ou une erreur.
func scanIDPositions(rows *sql.Rows) ([]int64, []int, error) {
	defer rows.Close()
	var ids []int64
	var positions []int
	for rows.Next() {
		var id int64
		var pos int
		if err := rows.Scan(&id, &pos); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		positions = append(positions, pos)
	}
	return ids, positions, rows.Err()
}
