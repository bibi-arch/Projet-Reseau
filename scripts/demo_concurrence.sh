#!/usr/bin/env bash
##
# @file demo_concurrence.sh
# @author Bibiane Gagné-Caron
# @brief Démonstration de la concurrence : piges simultanées avec curl sur un serveur démarré.
##
set -euo pipefail

BASE="${1:-http://localhost:8080}/api/deck"
OUT="$(mktemp -d)"
trap 'rm -rf "$OUT"' EXIT

deck_id() { sed 's/.*"deck_id":"\([^"]*\)".*/\1/'; }

# pige N fois count=1 en parallèle ; chaque réponse va dans son propre fichier
draw_parallel() {
  local id="$1" n="$2" dir="$3"
  mkdir -p "$dir"
  for i in $(seq 1 "$n"); do
    curl -s "$BASE/$id/draw/?count=1" > "$dir/$i.json" &
  done
  wait
}

# En-tête en forme de carte à jouer : card_banner <numéro> <couleur> <titre> <résumé>
card_banner() {
  echo
  echo " .------."
  printf ' |%s     |   %s\n' "$1" "$3"
  printf ' |  %s   |   %s\n' "$2" "$4"
  printf ' |     %s|\n' "$1"
  echo " '------'"
}

card_banner 1 '♠' 'TEST 1 : DECK NON MÉLANGÉ' '60 piges simultanées sur 52 cartes'
ID=$(curl -s "$BASE/new/" | deck_id)
echo "deck: $ID"
START=$(date +%s%N)
draw_parallel "$ID" 60 "$OUT/a"
END=$(date +%s%N)

CARDS=$(cat "$OUT"/a/*.json | grep -o '"code":"[^"]*"' | cut -d'"' -f4)
TOTAL=$(echo "$CARDS" | wc -l)
UNIQUE=$(echo "$CARDS" | sort -u | wc -l)
ERRORS=$(grep -l '"success":false' "$OUT"/a/*.json | wc -l)
echo "cartes reçues: $TOTAL, distinctes: $UNIQUE, refus (\"Deck is empty\"): $ERRORS"
echo "durée: $(( (END - START) / 1000000 )) ms"
[ "$TOTAL" -eq 52 ] && [ "$UNIQUE" -eq 52 ] && echo "OK : les 52 cartes, chacune une seule fois" || echo "ÉCHEC"

card_banner 2 '♥' 'TEST 2 : DECK DE 6 PAQUETS MÉLANGÉ' '150 piges simultanées sur 312 cartes'
ID=$(curl -s "$BASE/new/shuffle/?deck_count=6" | deck_id)
draw_parallel "$ID" 150 "$OUT/b"
CARDS=$(cat "$OUT"/b/*.json | grep -o '"code":"[^"]*"' | cut -d'"' -f4)
TOTAL=$(echo "$CARDS" | wc -l)
MAX=$(echo "$CARDS" | sort | uniq -c | sort -rn | head -1 | awk '{print $1}')
REMAINING=$(curl -s "$BASE/$ID/shuffle/?remaining=true" | grep -o '"remaining":[0-9]*' | cut -d: -f2)
echo "cartes reçues: $TOTAL, restantes: $REMAINING, total: $((TOTAL + REMAINING)) (attendu 312)"
echo "copies max d'une même carte: $MAX (au plus 6)"
[ $((TOTAL + REMAINING)) -eq 312 ] && [ "$MAX" -le 6 ] && echo "OK : aucune carte perdue ni dupliquée" || echo "ÉCHEC"
