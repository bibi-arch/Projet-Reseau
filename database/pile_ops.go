/**
 * @file pile_ops.go
 * @author Bibiane Gagné-Caron
 * @brief Opérations sur les piles : ajout, liste, mélange, pige et retour.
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
)

// pileEntry est une carte dans une pile.
type pileEntry struct {
	id     int64 // pile_cards.id
	cardID int64
	card   models.Card
}

// AddToPile ajoute des cartes pigées sur le dessus d'une pile, et crée la pile au besoin.
//
// Une carte qui est déjà dans une autre pile est déplacée.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - pile : nom de la pile
//   - codes : codes des cartes à ajouter
//
// Retour : l'état du deck après l'opération, ou une erreur.
func (p *WorkerPool) AddToPile(ctx context.Context, deckID, pile string, codes []string) (models.DeckState, error) {
	return p.writeState(ctx, models.OpPileAdd, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		if _, err := deckShuffled(ctx, tx, deckID); err != nil {
			return models.DeckState{}, err
		}
		ids := make([]int64, 0, len(codes))
		for _, code := range codes {
			id, err := drawnCard(ctx, tx, deckID, code)
			if err != nil {
				return models.DeckState{}, err
			}
			ids = append(ids, id)
		}

		if _, err := tx.ExecContext(ctx, "INSERT INTO piles (deck_id, name) VALUES (?, ?) ON CONFLICT (deck_id, name) DO NOTHING", deckID, pile); err != nil {
			return models.DeckState{}, err
		}
		pileID, err := findPile(ctx, tx, deckID, pile)
		if err != nil {
			return models.DeckState{}, err
		}
		var top int
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(position), 0) FROM pile_cards WHERE pile_id = ?", pileID).Scan(&top); err != nil {
			return models.DeckState{}, err
		}

		// card_id est UNIQUE : une carte d'une autre pile change simplement de pile.
		var query strings.Builder
		query.WriteString("INSERT INTO pile_cards (pile_id, card_id, position) VALUES ")
		args := make([]any, 0, len(ids)*3)
		for i, id := range ids {
			if i > 0 {
				query.WriteString(", ")
			}
			query.WriteString("(?, ?, ?)")
			args = append(args, pileID, id, top+1+i)
		}
		query.WriteString(" ON CONFLICT (card_id) DO UPDATE SET pile_id = excluded.pile_id, position = excluded.position")
		if _, err := tx.ExecContext(ctx, query.String(), args...); err != nil {
			return models.DeckState{}, err
		}
		return pileState(ctx, tx, deckID)
	})
}

// ListPile renvoie toutes les piles du deck, avec les cartes de la pile demandée.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - pile : nom de la pile à lister
//
// Retour : l'état du deck avec ses piles, ou ErrPileNotFound.
func (p *WorkerPool) ListPile(ctx context.Context, deckID, pile string) (models.DeckState, error) {
	data, err := p.Read(ctx, models.OpPileList, func(ctx context.Context, db *sql.DB) (any, error) {
		rows, err := db.QueryContext(ctx, `
			SELECT p.name, c.code, c.value, c.suit,
			       (SELECT COUNT(*) FROM cards WHERE deck_id = ? AND state = 'deck')
			FROM piles p
			LEFT JOIN pile_cards pc ON pc.pile_id = p.id
			LEFT JOIN cards c ON c.id = pc.card_id
			WHERE p.deck_id = ?
			ORDER BY p.id, pc.position`, deckID, deckID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		state := models.DeckState{DeckID: deckID, Piles: make(map[string]models.PileInfo)}
		found := false
		for rows.Next() {
			var name string
			var code, value, suit sql.NullString
			if err := rows.Scan(&name, &code, &value, &suit, &state.Remaining); err != nil {
				return nil, err
			}
			info := state.Piles[name]
			if name == pile {
				found = true
				if info.Cards == nil {
					info.Cards = []models.Card{}
				}
			}
			if code.Valid {
				info.Remaining++
				if name == pile {
					info.Cards = append(info.Cards, models.Card{Code: code.String, Value: value.String, Suit: suit.String})
				}
			}
			state.Piles[name] = info
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if !found {
			return nil, models.ErrPileNotFound
		}
		return state, nil
	})
	if err != nil {
		return models.DeckState{}, err
	}
	return data.(models.DeckState), nil
}

// ShufflePile mélange les cartes d'une pile sans toucher au deck ni aux autres piles.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - pile : nom de la pile
//
// Retour : l'état du deck après l'opération, ou une erreur.
func (p *WorkerPool) ShufflePile(ctx context.Context, deckID, pile string) (models.DeckState, error) {
	return p.writeState(ctx, models.OpPileShuffle, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		pileID, err := findPile(ctx, tx, deckID, pile)
		if err != nil {
			return models.DeckState{}, err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id, position FROM pile_cards WHERE pile_id = ?", pileID)
		if err != nil {
			return models.DeckState{}, err
		}
		ids, positions, err := scanIDPositions(rows)
		if err != nil {
			return models.DeckState{}, err
		}
		rand.Shuffle(len(positions), func(i, j int) { positions[i], positions[j] = positions[j], positions[i] })
		if err := setPositions(ctx, tx, pileCardPositions, ids, positions); err != nil {
			return models.DeckState{}, err
		}
		return pileState(ctx, tx, deckID)
	})
}

// DrawFromPile retire des cartes d'une pile : celles de codes, sinon count cartes selon mode.
//
// Les cartes retirées retournent dans la main du joueur.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - pile : nom de la pile
//   - mode : dessus, dessous ou au hasard
//   - codes : codes des cartes à piger (nil pour utiliser count)
//   - count : nombre de cartes à piger
//
// Retour : l'état du deck avec les cartes pigées, ou une erreur.
func (p *WorkerPool) DrawFromPile(ctx context.Context, deckID, pile string, mode models.PileDrawMode, codes []string, count int) (models.DeckState, error) {
	return p.writeState(ctx, models.OpPileDraw, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		pileID, err := findPile(ctx, tx, deckID, pile)
		if err != nil {
			return models.DeckState{}, err
		}
		entries, err := pileEntries(ctx, tx, pileID)
		if err != nil {
			return models.DeckState{}, err
		}
		if len(entries) == 0 {
			return models.DeckState{}, models.ErrPileEmpty
		}

		var picked []pileEntry
		if codes != nil {
			if picked, err = entriesByCode(entries, codes); err != nil {
				return models.DeckState{}, err
			}
		} else {
			if count > len(entries) {
				return models.DeckState{}, models.ErrNotEnoughCards
			}
			switch mode {
			case models.DrawTop: // le haut est la plus grande position
				for i := range count {
					picked = append(picked, entries[len(entries)-1-i])
				}
			case models.DrawBottom:
				picked = entries[:count]
			case models.DrawRandom:
				for _, i := range rand.Perm(len(entries))[:count] {
					picked = append(picked, entries[i])
				}
			}
		}

		ids := make([]int64, len(picked))
		cards := make([]models.Card, len(picked))
		for i, e := range picked {
			ids[i], cards[i] = e.id, e.card
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM pile_cards WHERE id IN ("+placeholders(len(ids))+")", idArgs(ids)...); err != nil {
			return models.DeckState{}, err
		}

		state, err := pileState(ctx, tx, deckID)
		if err != nil {
			return models.DeckState{}, err
		}
		state.Cards = cards
		return state, nil
	})
}

// ReturnPile remet sous le deck toutes les cartes de la pile, ou seulement celles de codes.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - deckID : identifiant du deck
//   - pile : nom de la pile
//   - codes : codes des cartes à retourner (nil pour toute la pile)
//
// Retour : l'état du deck après l'opération, ou une erreur.
func (p *WorkerPool) ReturnPile(ctx context.Context, deckID, pile string, codes []string) (models.DeckState, error) {
	return p.writeState(ctx, models.OpPileReturn, func(ctx context.Context, tx *sql.Tx) (models.DeckState, error) {
		shuffled, err := deckShuffled(ctx, tx, deckID)
		if err != nil {
			return models.DeckState{}, err
		}
		pileID, err := findPile(ctx, tx, deckID, pile)
		if err != nil {
			return models.DeckState{}, err
		}
		entries, err := pileEntries(ctx, tx, pileID)
		if err != nil {
			return models.DeckState{}, err
		}
		if codes != nil {
			if entries, err = entriesByCode(entries, codes); err != nil {
				return models.DeckState{}, err
			}
		}

		ids := make([]int64, len(entries))
		for i, e := range entries {
			ids[i] = e.cardID
		}
		if err := returnCards(ctx, tx, deckID, ids); err != nil {
			return models.DeckState{}, err
		}

		state, err := pileState(ctx, tx, deckID)
		if err != nil {
			return models.DeckState{}, err
		}
		state.Shuffled = shuffled
		return state, nil
	})
}

// findPile cherche l'id d'une pile à partir de son nom.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - q : la base ou la transaction
//   - deckID : identifiant du deck
//   - name : nom de la pile
//
// Retour : l'id de la pile, ou ErrPileNotFound.
func findPile(ctx context.Context, q querier, deckID, name string) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, "SELECT id FROM piles WHERE deck_id = ? AND name = ?", deckID, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, models.ErrPileNotFound
	}
	return id, err
}

// pileEntries renvoie les cartes de la pile, du dessous vers le dessus.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - q : la base ou la transaction
//   - pileID : id de la pile
//
// Retour : les cartes de la pile, ou une erreur.
func pileEntries(ctx context.Context, q querier, pileID int64) ([]pileEntry, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT pc.id, c.id, c.code, c.value, c.suit
		FROM pile_cards pc JOIN cards c ON c.id = pc.card_id
		WHERE pc.pile_id = ?
		ORDER BY pc.position`, pileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []pileEntry
	for rows.Next() {
		var e pileEntry
		if err := rows.Scan(&e.id, &e.cardID, &e.card.Code, &e.card.Value, &e.card.Suit); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// entriesByCode choisit les cartes de la pile demandées, dans l'ordre de codes.
//
// Paramètres :
//   - entries : cartes de la pile
//   - codes : codes demandés
//
// Retour : les cartes choisies, ou ErrCardNotFoundInPile.
func entriesByCode(entries []pileEntry, codes []string) ([]pileEntry, error) {
	byCode := make(map[string]pileEntry, len(entries))
	for _, e := range entries {
		byCode[e.card.Code] = e
	}
	picked := make([]pileEntry, 0, len(codes))
	for _, code := range codes {
		e, ok := byCode[code]
		if !ok {
			return nil, fmt.Errorf("%w: %s", models.ErrCardNotFoundInPile, code)
		}
		picked = append(picked, e)
	}
	return picked, nil
}

// pileState renvoie le nombre de cartes restantes du deck et de chaque pile.
//
// Paramètres :
//   - ctx : le contexte de la requête
//   - q : la base ou la transaction
//   - deckID : identifiant du deck
//
// Retour : l'état du deck avec ses piles, ou une erreur.
func pileState(ctx context.Context, q querier, deckID string) (models.DeckState, error) {
	rem, err := remaining(ctx, q, deckID)
	if err != nil {
		return models.DeckState{}, err
	}
	rows, err := q.QueryContext(ctx, `
		SELECT p.name, COUNT(pc.id)
		FROM piles p LEFT JOIN pile_cards pc ON pc.pile_id = p.id
		WHERE p.deck_id = ?
		GROUP BY p.id`, deckID)
	if err != nil {
		return models.DeckState{}, err
	}
	defer rows.Close()

	piles := make(map[string]models.PileInfo)
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return models.DeckState{}, err
		}
		piles[name] = models.PileInfo{Remaining: n}
	}
	if err := rows.Err(); err != nil {
		return models.DeckState{}, err
	}
	return models.DeckState{DeckID: deckID, Remaining: rem, Piles: piles}, nil
}
