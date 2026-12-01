# TP1 - API de Gestion de Cartes à Jouer avec Concurrence Avancée

## Description

Vous devez créer un gestionnaire de paquets de cartes permettant à des millions d'utilisateurs de générer des ensembles de cartes virtuelles, de piger des cartes, de mélanger, et d'effectuer diverses opérations sur ces paquets. Le tout accessible via une API REST en ligne.

Vous devrez réaliser une implémentation Go du site [Deck of Cards API](https://deckofcardsapi.com), en reproduisant **exactement** les mêmes endpoints et formats de réponse (seule différence voulue : les valeurs textuelles des cartes sont en français, voir la terminologie ci-dessous), avec une architecture moderne utilisant la concurrence Go et une gestion robuste des accès à la base de données.

## Objectifs d'apprentissage

- Maîtriser les patterns de concurrence en Go (channels, goroutines, pools de workers)
- Gérer les race conditions et synchronisation
- Implémenter un pool de workers adapté à SQLite (lectures en parallèle, écritures une à la fois)
- Propager un `context.Context` (délai) du handler jusqu'à la base de données
- Créer une API REST complète et robuste
- Gérer les erreurs de manière appropriée

## Notions du cours réinvesties

Ce TP est la consolidation des cours 1 à 10. Chaque exigence de l'énoncé mobilise des notions déjà vues (quelques fonctions de la bibliothèque standard non vues en classe, comme `rand.Shuffle`, sont indiquées directement dans l'énoncé) :

| Exigence du TP | Notions | Cours |
|---|---|---|
| Récupération des paniques (middleware) | `panic`, `recover`, `defer` | 2 |
| Structure du projet en paquetages, tests unitaires | Paquetages et modules, `go test` | 4 |
| Tests de charge concurrents | Goroutines, `sync.WaitGroup` | 4, 6 |
| Worker pool, channel de réponse unique par requête | Channels, `select`, pool de workers, channel de channel | 5, 8 |
| Benchmark d'une opération | `go test -bench` | 5 |
| Cache mémoire des decks | `sync.RWMutex` | 6, 7 |
| Exécution sans condition de course | `go test -race`, `go run -race` | 6 |
| Arrêt propre du pool, sans fuite de goroutine | Fermeture de channels, `WaitGroup`, fuite de goroutine | 6, 8 |
| Délai et abandon des jobs expirés | `context.WithTimeout`, `ctx.Done()`, `ctx.Err()` | 9 |
| Réponses JSON et images SVG | `io.Writer`, `json.NewEncoder` | 9, 10 |
| API REST, routes avec paramètres | Serveur web, `http.ServeMux` (`"GET /api/deck/{deck_id}/draw/{$}"`, `r.PathValue`), codes HTTP | 10 |
| Base de données | `database/sql`, requêtes paramétrées, transactions, méthodes `...Context` | 10 |
| Middlewares (délai, identifiant de requête) | Middleware, `context.WithValue` | 10 |
| Historique des opérations après la réponse | `context.WithoutCancel` | 10 |
| Tests des handlers | `net/http/httptest` | 10 |

## Terminologie

### mpaquet (multi-deck)
Représente un ensemble de plusieurs paquets de cartes. Par exemple, un mpaquet de 6 paquets contient 312 cartes (6 × 52), comme utilisé au Blackjack.

### paquet (deck)
Un ensemble standard de 52 cartes (ou 54 avec jokers) allant de l'As au Roi pour chaque couleur.

### carte (card)
Une carte à jouer standard.

**Codes de cartes (2 caractères):**
- Premier caractère = Valeur: `A`, `2`-`10`, `J`, `Q`, `K`
- Deuxième caractère = Couleur: `S` (Spades/Pique), `H` (Hearts/Cœur), `D` (Diamonds/Carreau), `C` (Clubs/Trèfle)
- Exemples: `AS` (As de Pique), `10H` (10 de Cœur), `KD` (Roi de Carreau)

**Valeurs textuelles (en français):**
- `AS`, `2`-`10`, `VALET`, `REINE`, `ROI`

**Couleurs textuelles (en français):**
- `PIQUE`, `COEUR`, `CARREAU`, `TREFLE`

### pile (pile/stack)
Une pile est un emplacement de stockage nommé **appartenant à un deck spécifique** où vous pouvez organiser des cartes qui ont été pigées. Chaque deck peut avoir plusieurs piles avec des noms différents.

**Flux des cartes:**
```
DECK (cartes non pigées)
    ↓ 
  [draw] → Cartes pigées (retirées du deck, "en main")
    ↓
  [pile/add] → PILE nommée (stockage organisé: "discard", "player1", "hand", etc.)
```

**Exemples d'utilisation:**
- **Mains de joueurs**: `/pile/player1/`, `/pile/player2/`, `/pile/dealer/`
- **Défausse**: `/pile/discard/`
- **Cartes brûlées**: `/pile/burned/`
- **Cartes communes** (poker): `/pile/community/`

**Points importants:**
- Les piles sont créées automatiquement à la première utilisation (pas besoin de les créer explicitement)
- Une pile appartient toujours à un deck spécifique (identifié par `deck_id`)
- Les cartes pigées ne vont **pas automatiquement** dans une pile - vous devez les y ajouter manuellement
- Les piles ne fonctionnent **pas** avec les decks multiples (deck_count > 1)
- Vous pouvez déplacer des cartes entre piles, ou les retourner au deck principal

## Architecture Technique

### Dépendances

Utilisez uniquement la bibliothèque standard de Go, avec **une seule dépendance externe permise : le pilote SQLite** (`github.com/mattn/go-sqlite3`, vu au cours 10), puisque `database/sql` n'en fournit aucun. En particulier :

- **Routage** : le routeur standard `http.ServeMux` (motifs avec méthode et paramètres, par exemple `"GET /api/deck/{deck_id}/pile/{pile_name}/add/{$}"`, et `r.PathValue("deck_id")`), pas de bibliothèque de routage externe
- **Mélange** : `math/rand/v2` (par exemple `rand.Shuffle`, qui mélange une slice sur place)
- **Identifiants de deck** : générés au hasard (lettres et chiffres, comme `3p40paa87x90`) ; vérifiez qu'un identifiant n'existe pas déjà avant de l'utiliser
- **Tests** : `testing` et `net/http/httptest`

### 1. Pool de Workers pour SQLite

SQLite accepte plusieurs lectures simultanées, mais **une seule écriture à la fois** pour toute la base : si deux connexions écrivent en même temps, la seconde attend (jusqu'à 5 secondes par défaut avec `mattn/go-sqlite3`), puis reçoit l'erreur `database is locked`. Votre pool de workers doit respecter cette contrainte.

**Architecture requise:**

```
                                 ┌─→ Channel lectures  → 1 à 3 workers lecteurs ─┐
Client Request → Handler ──(op)──┤                                                ├─→ SQLite (WAL)
                                 └─→ Channel écritures → 1 seul worker écrivain ─┘
                                              ↓
                                 Channel de réponse → Handler → Client
```

**Spécifications:**

- Un channel de **lectures**, servi par **1 à 3 workers** (configurable)
- Un channel d'**écritures**, servi par **un seul worker**
- La base est ouverte en mode WAL, qui permet de lire pendant qu'une écriture est en cours : exécutez `db.Exec("PRAGMA journal_mode=WAL")` une fois au démarrage
- Chaque requête attend sa réponse sur un channel de réponse **unique**
- Chaque opération de l'API qui modifie des données (créer un deck, piger, mélanger, ajouter à une pile, retourner des cartes) est traitée comme **un seul job** d'écriture, exécuté dans une transaction SQL (`BeginTx`, `Commit`, `Rollback`, voir le cours 10). Ne la découpez jamais en « lire, puis écrire » dans deux jobs séparés : deux requêtes simultanées pourraient piger la même carte.
- Chaque job transporte le contexte de la requête. Le handler attend la réponse avec un `select` entre le channel de réponse et `ctx.Done()` : si le délai expire avant la réponse, il abandonne et répond avec l'erreur `"Request timeout"`
- Un worker qui reçoit un job dont le contexte est déjà annulé (client parti, délai dépassé) ne l'exécute pas : il vérifie `ctx.Err()` avant de commencer, et utilise les méthodes `...Context` de `database/sql` (`QueryContext`, `ExecContext`, `BeginTx`)
- **Arrêt propre** : le pool offre une méthode `Close()` qui ferme les channels de requêtes et attend la fin de tous les workers (`sync.WaitGroup`). Aucune goroutine ne doit rester bloquée après `Close()` ; vos tests doivent l'appeler

**Objectif de performance :** votre serveur doit traiter le **plus grand nombre possible de requêtes simultanées**. Concevez l'architecture en conséquence : transactions d'écriture courtes (le worker écrivain ne doit jamais attendre autre chose que la base), lectures en parallèle, aucun verrou global qui sérialiserait des opérations qui pourraient avancer en même temps (par exemple deux decks différents lus en parallèle). Notez que la plupart des endpoints modifient des données : le gain vient surtout de transactions d'écriture très courtes, et les lectures parallèles (liste d'une pile, cache des decks) sont un complément.

Expliquez dans `ARCHITECTURE.md` pourquoi les lectures peuvent être parallèles, mais pas les écritures, et ce que vous avez fait pour maximiser le nombre de requêtes simultanées.

**Structure suggérée:**

```go
type DBRequest struct {
    Operation string
    Data      any
    Response  chan DBResponse
}

type DBResponse struct {
    Data  any
    Error error
}

type WorkerPool struct {
    lectures  chan DBRequest
    ecritures chan DBRequest
    lecteurs  int      // nombre de workers lecteurs (1 à 3)
    db        *sql.DB
    // Ajoutez vos champs nécessaires
}
```

### 2. Détection et Prévention des Race Conditions

Vous devez:
- Utiliser `sync.Mutex` ou `sync.RWMutex` pour protéger les structures partagées
- Utiliser le détecteur de race conditions de Go: `go run -race main.go`
- Documenter dans votre code où les race conditions pourraient survenir
- Implémenter des tests de concurrence démontrant la robustesse

### 3. Base de Données SQLite

Vous devez concevoir un schéma de base de données optimisé pour supporter toutes les fonctionnalités de l'API.

Vous devez documenter votre schéma dans le fichier `ARCHITECTURE.md` avec justification de vos choix de conception et d'optimisation.

### 4. Middlewares

Chaque requête passe par une chaîne de middlewares, dans cet ordre :

1. **Récupération de panique** : `net/http` rattrape déjà une panique dans un handler, mais se contente alors de couper la connexion, sans aucune réponse. Avec un `defer` et `recover()`, le middleware répond proprement l'erreur `"Internal server error"` (code 500). Attention : une panique dans une goroutine lancée par le handler (comme celle de l'historique) n'est rattrapée par aucun des deux et arrête tout le programme.
2. **Délai** : ajoute un `context.WithTimeout` au contexte de la requête (2 secondes par défaut, configurable). C'est ce contexte qui est transmis au worker pool.
3. **Identifiant de requête** : génère un identifiant unique pour chaque requête et l'ajoute au contexte avec `context.WithValue` (clé d'un type défini, pas une simple `string`). Il est repris dans l'historique des opérations. Un nombre tiré au hasard ne garantit pas l'unicité : utilisez plutôt un compteur partagé protégé par un mutex ou `sync/atomic` (cours 6).

### 5. Cache mémoire des decks

Gardez en mémoire une `map` des decks existants (`deck_id` → nombre de paquets), chargée depuis la base au démarrage et mise à jour à chaque création de deck. Les handlers la consultent pour rejeter rapidement, sans passer par la base, un `deck_id` inconnu (`"Deck not found"`) ou une opération de pile sur un deck multiple (`"Pile operations not supported with multiple decks"`).

Cette `map` est lue par toutes les requêtes et modifiée rarement : protégez-la avec un `sync.RWMutex` (`RLock` pour les lectures, `Lock` pour les ajouts). Justifiez ce choix dans `ARCHITECTURE.md`.

### 6. Historique des opérations

Chaque opération qui modifie des données (création, pige, mélange, piles, retour) est ajoutée à une table `historique` : horodatage, identifiant de requête, opération, `deck_id`.

L'historique ne doit pas retarder la réponse au client : écrivez-le **après** avoir répondu, dans une goroutine qui soumet un job d'écriture au worker pool. Cette goroutine utilise `context.WithoutCancel(r.Context())` pour garder l'identifiant de requête sans être annulée à la fin du handler, et y ajoute son propre `context.WithTimeout` (5 secondes) pour ne jamais rester bloquée.

**Ordre d'arrêt :** une goroutine d'historique peut encore soumettre un job après la réponse. Avant d'appeler `Close()` sur le pool, attendez la fin de toutes ces goroutines (par exemple avec un `sync.WaitGroup` dédié) : envoyer sur un channel déjà fermé provoque une panique (`send on closed channel`, cours 6).

## Fonctionnalités REST (API Endpoints)

**IMPORTANT:** Vous devez implémenter **exactement** les mêmes endpoints que [deckofcardsapi.com](https://deckofcardsapi.com/). Tous les exemples ci-dessous sont tirés directement du site officiel (valeurs textuelles traduites en français).

### 1. Créer un nouveau deck non mélangé

**Endpoint:**
```
GET /api/deck/new/
```

**Paramètres query optionnels:**
- `deck_count` (int, défaut: 1) - Nombre de paquets
- `jokers_enabled` (bool, défaut: false) - Inclure deux jokers

**Exemples:**
```
GET /api/deck/new/
GET /api/deck/new/?deck_count=6
GET /api/deck/new/?jokers_enabled=true
```

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "shuffled": false,
    "remaining": 52
}
```

**Description:** Ouvre un paquet de cartes neuf. Les cartes sont ordonnées: As-Pique, 2-Pique, 3-Pique... suivi des Carreaux, Trèfles, puis Coeurs.

### 2. Créer un nouveau deck mélangé

**Endpoint:**
```
GET /api/deck/new/shuffle/
```

**Paramètres query optionnels:**
- `deck_count` (int, défaut: 1)
- `jokers_enabled` (bool, défaut: false)

**Exemples:**
```
GET /api/deck/new/shuffle/
GET /api/deck/new/shuffle/?deck_count=6
```

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "shuffled": true,
    "remaining": 52
}
```

### 3. Créer un deck partiel (cartes spécifiques)

**Endpoint:**
```
GET /api/deck/new/shuffle/?cards=AS,2S,KS,AD,2D,KD,AC,2C,KC,AH,2H,KH
```

**Paramètres query:**
- `cards` (string) - Codes de cartes séparés par des virgules (insensible à la casse)

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "shuffled": true,
    "remaining": 12
}
```

**Description:** Crée un deck avec seulement les cartes spécifiées. Dans cet exemple, tous les As, 2 et Rois.

### 4. Mélanger un deck existant

**Endpoint:**
```
GET /api/deck/<<deck_id>>/shuffle/
GET /api/deck/<<deck_id>>/shuffle/?remaining=true
```

**Paramètres query optionnels:**
- `remaining` (bool, défaut: false) - Si true, mélange seulement les cartes restantes dans le deck principal, laissant les piles et cartes pigées intactes

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "shuffled": true,
    "remaining": 52
}
```

**Description:** Ne jetez pas un deck quand vous voulez juste mélanger. Incluez le deck_id pour mélanger vos cartes.

### 5. Piger des cartes

**Endpoint:**
```
GET /api/deck/<<deck_id>>/draw/?count=2
```

**Paramètres query optionnels:**
- `count` (int, défaut: 1) - Nombre de cartes à piger

**Ordre des cartes :** l'ordre d'un deck est fixé à sa création puis à chaque mélange, et doit être enregistré dans la base (par exemple une colonne de position). Piger retire toujours les cartes **du dessus**, dans cet ordre. Le hasard n'intervient **que** lors d'un mélange : il est interdit de choisir des cartes au hasard au moment de piger dans le deck (ni `ORDER BY RANDOM()`, ni tirage aléatoire en Go). La seule exception est la pige aléatoire dans une pile (`/pile/<<pile_name>>/draw/random/`, endpoint 9), qui est aléatoire par définition. Ainsi, deux requêtes simultanées sur un même deck doivent recevoir des cartes différentes et consécutives, ce que vos tests doivent vérifier.

**TIP:** Remplacez `<<deck_id>>` par `new` pour créer un deck mélangé et piger des cartes dans la même requête.

**Exemple:**
```
GET /api/deck/new/draw/?count=2
```

**Réponse:**
```json
{
    "success": true,
    "deck_id": "kxozasf3edqu",
    "cards": [
        {
            "code": "6H",
            "image": "http://localhost:8080/static/img/6H.svg",
            "value": "6",
            "suit": "COEUR"
        },
        {
            "code": "5S",
            "image": "http://localhost:8080/static/img/5S.svg",
            "value": "5",
            "suit": "PIQUE"
        }
    ],
    "remaining": 50
}
```

**Note:** Vous devez servir uniquement des images SVG (pas de PNG).

### 6. Ajouter des cartes à une pile

**Endpoint:**
```
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/add/?cards=AS,2S
```

**Paramètres URL:**
- `deck_id` - Identifiant du deck auquel la pile appartient
- `pile_name` - Nom de la pile (créée automatiquement si elle n'existe pas)

**Paramètres query:**
- `cards` (string, requis) - Liste de codes de cartes **déjà pigées** séparés par des virgules

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "remaining": 12,
    "piles": {
        "discard": {
            "remaining": 2
        }
    }
}
```

**Description:** Les piles peuvent être utilisées pour défausser, pour les mains des joueurs, ou autre. Les piles sont créées à la volée, donnez simplement un nom à la pile et ajoutez une carte **qui a été pigée**. Si la pile n'existait pas avant, elle existe maintenant. 

**Important:** Vous ne pouvez ajouter à une pile que des cartes qui ont été préalablement pigées du deck (via `/draw/`). Une carte ne peut pas être ajoutée directement du deck à une pile sans avoir été pigée d'abord.

**Note:** Ceci ne fonctionne pas avec les decks multiples (deck_count > 1).

### 7. Lister les cartes d'une pile

**Endpoint:**
```
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/list/
```

**Paramètres URL:**
- `deck_id` - Identifiant du deck
- `pile_name` - Nom de la pile à lister

**Réponse:**
```json
{
    "success": true,
    "deck_id": "d5x0uw65g416",
    "remaining": 42,
    "piles": {
        "player1": {
            "remaining": 3
        },
        "player2": {
            "cards": [
                {
                    "image": "http://localhost:8080/static/img/KH.svg",
                    "value": "ROI",
                    "suit": "COEUR",
                    "code": "KH"
                },
                {
                    "image": "http://localhost:8080/static/img/8C.svg",
                    "value": "8",
                    "suit": "TREFLE",
                    "code": "8C"
                }
            ],
            "remaining": 2
        }
    }
}
```

**Description:** Affiche toutes les piles associées au deck. Pour les piles spécifiées dans l'URL, retourne la liste complète des cartes. Pour les autres piles, retourne seulement le nombre de cartes.

**Note:** Ceci ne fonctionne pas avec les decks multiples.

### 8. Mélanger une pile

**Endpoint:**
```
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/shuffle/
```

**Paramètres URL:**
- `deck_id` - Identifiant du deck
- `pile_name` - Nom de la pile à mélanger

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "remaining": 12,
    "piles": {
        "discard": {
            "remaining": 2
        }
    }
}
```

**Description:** Mélange aléatoirement l'ordre des cartes dans une pile spécifique, sans affecter le deck principal ou les autres piles.

**Note:** Ceci ne fonctionne pas avec les decks multiples.

### 9. Piger des cartes d'une pile

**Endpoints:**
```
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/draw/?cards=AS
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/draw/?count=2
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/draw/bottom/
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/draw/random/
```

**Paramètres URL:**
- `deck_id` - Identifiant du deck
- `pile_name` - Nom de la pile d'où piger

**Paramètres query:**
- `cards` (string, optionnel) - Codes spécifiques de cartes à piger de la pile
- `count` (int, optionnel) - Nombre de cartes à piger

**Variantes:**
- **Par défaut** (ou `/draw/top/`) : Pige du haut de la pile (comportement de stack/LIFO)
- **/bottom/** : Pige du bas de la pile (comportement de queue/FIFO)
- **/random/** : Pige des cartes aléatoires de la pile

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "remaining": 12,
    "piles": {
        "discard": {
            "remaining": 1
        }
    },
    "cards": [
        {
            "image": "http://localhost:8080/static/img/AS.svg",
            "value": "AS",
            "suit": "PIQUE",
            "code": "AS"
        }
    ]
}
```

**Description:** Retire des cartes d'une pile existante. Les cartes retirées sont retournées dans la réponse et ne sont plus dans la pile (elles redeviennent "pigées" / en main).

### 10. Retourner des cartes au deck

**Endpoints:**
```
GET /api/deck/<<deck_id>>/return/
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/return/
GET /api/deck/<<deck_id>>/return/?cards=AS,2S
GET /api/deck/<<deck_id>>/pile/<<pile_name>>/return/?cards=AS,2S
```

**Paramètres URL:**
- `deck_id` - Identifiant du deck
- `pile_name` - (optionnel) Nom de la pile d'où retourner les cartes

**Paramètres query:**
- `cards` (string, optionnel) - Liste de codes de cartes à retourner (si valide)

**Variantes:**
- **/deck/{id}/return/** : Retourne toutes les cartes pigées (qui ne sont dans aucune pile) au deck
- **/deck/{id}/return/?cards=...** : Retourne des cartes spécifiques pigées au deck
- **/pile/{name}/return/** : Retourne toutes les cartes de la pile au deck
- **/pile/{name}/return/?cards=...** : Retourne des cartes spécifiques de la pile au deck

**Réponse:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "shuffled": false,
    "remaining": 52,
    "piles": {
        "discard": {
            "remaining": 0
        }
    }
}
```

**Description:** Utilisez cet appel pour retourner des cartes qui ont été pigées ou des cartes d'une pile vers le deck principal pour les réutiliser. Les deux versions peuvent prendre le paramètre `cards` pour une liste de cartes à retourner (si valides).

### 11. Servir les images des cartes

**Endpoints:**
```
GET /static/img/<<code>>.svg
GET /static/img/back.svg
```

**Exemples:**
```
GET /static/img/AS.svg
GET /static/img/10H.svg
GET /static/img/back.svg
```

**Description:** Servir les images SVG pour chaque carte, ainsi que l'image du dos d'une carte. Vous pouvez utiliser `http.FileServer`, ou lire le fichier et le copier dans la réponse (`w` est un `io.Writer`). Les réponses JSON sont écrites directement dans la réponse avec `json.NewEncoder(w)`.

## Format JSON Standardisé

Toutes les réponses doivent suivre le format exact de l'API originale:

**Succès:**
```json
{
    "success": true,
    "deck_id": "3p40paa87x90",
    "shuffled": false,
    "remaining": 52,
    "cards": [
        {
            "code": "AS",
            "image": "http://localhost:8080/static/img/AS.svg",
            "value": "AS",
            "suit": "PIQUE"
        }
    ],
    "piles": {
        "discard": {
            "remaining": 5
        }
    }
}
```

**Erreur:**
```json
{
    "success": false,
    "deck_id": "invalid_id",
    "error": "Deck not found"
}
```

## Gestion des Erreurs

Implémenter des messages d'erreur clairs et spécifiques:

### Erreurs de Deck
- `"Deck not found"` - Le deck_id n'existe pas
- `"Not enough cards remaining"` - Pas assez de cartes à piger
- `"Deck is empty"` - Aucune carte restante

### Erreurs de Cartes
- `"Invalid card code"` - Format de carte invalide (ex: "99Z")
- `"Card not found in pile"` - Carte demandée absente de la pile
- `"Duplicate cards in request"` - Codes de cartes dupliqués
- `"Card not found in deck"` - Carte spécifiée n'existe pas dans le deck

### Erreurs de Pile
- `"Pile not found"` - La pile spécifiée n'existe pas
- `"Pile is empty"` - Aucune carte dans la pile
- `"Pile operations not supported with multiple decks"` - Les piles ne fonctionnent pas avec deck_count > 1

### Erreurs Système
- `"Database error"` - Erreur d'accès à la BD
- `"Internal server error"` - Panique récupérée par le middleware (code 500)
- `"Request timeout"` - Le délai du contexte a expiré avant la réponse du worker pool (code 503)

### Erreurs de Paramètres
- `"Invalid parameter"` - Paramètre invalide ou manquant
- `"Parameter out of range"` - Valeur hors limites

**Codes HTTP:**
- 200: Succès
- 400: Erreur de paramètres
- 404: Ressource non trouvée
- 500: Erreur serveur
- 503: Service temporairement indisponible

## Tests de Concurrence Requis

Vos tests peuvent appeler directement vos fonctions et votre worker pool, ou passer par les handlers avec le package `net/http/httptest` ; au moins les tests d'isolation et de gestion d'erreurs doivent passer par les handlers avec `httptest`. Vous devez inclure des tests démontrant:

1. **Test de race conditions:**
   ```bash
   go test -race ./...
   ```

2. **Test de charge concurrent:**
   - 100+ requêtes simultanées sur le même deck
   - Vérifier l'intégrité des données (aucune carte dupliquée/perdue)
   - Sur un deck **non mélangé**, 52 requêtes simultanées de `draw/?count=1` doivent retourner, toutes ensemble, exactement les 52 cartes du deck, chacune une seule fois (l'ordre d'arrivée des réponses, lui, n'est pas prévisible)
   - Mesurer et rapporter le nombre de requêtes traitées par seconde (dans `README.md`) : durée totale mesurée avec `time.Now()` et `time.Since()`

3. **Test de timeout:**
   - Simuler un blocage (par exemple un worker volontairement lent) et vérifier que le contexte expire et que l'erreur `"Request timeout"` est retournée

4. **Test d'isolation:**
   - Plusieurs decks accédés simultanément
   - Vérifier qu'aucune interférence entre decks

5. **Test d'arrêt propre:**
   - Appeler `Close()` sur le pool et vérifier que la fonction se termine (aucun worker bloqué)

6. **Benchmark:**
   - Au moins un benchmark (`go test -bench`) d'une opération, par exemple piger une carte

7. **Test des erreurs:**
   - Avec `httptest`, vérifier le code HTTP et le message des principales erreurs (deck inexistant, pas assez de cartes, carte invalide, pile vide)

## Livrables

### 1. Code Source
- `main.go` - Point d'entrée et configuration du serveur
- `database/` - Gestion DB avec worker pool
- `handlers/` - Handlers HTTP et middlewares
- `models/` - Structures de données
- `utils/` - Fonctions utilitaires (conversions, validation)

### 2. Tests
- `*_test.go` - Tests unitaires et de concurrence
- Rapport de `go test -race` et résultat du benchmark

### 3. Documentation
- `README.md` - Instructions de démarrage et exemples d'utilisation
- `ARCHITECTURE.md` - Explication détaillée:
  - Schéma de base de données avec justifications
  - Architecture du worker pool
  - Gestion de la concurrence et race conditions
  - Choix du `sync.RWMutex` pour le cache des decks
  - Cheminement du contexte : middleware, handler, worker, base de données
  - Optimisations implémentées

### 4. Images
- Fichiers SVG pour toutes les cartes (52 cartes + jokers + dos)
- Vous pouvez utiliser des images SVG existantes ou créer les vôtres

### 5. Vidéo de Démonstration (5-10 minutes)
Montrer en utilisant des outils comme `curl`, Postman ou un client HTTP:

1. Démarrage du serveur
2. Création de plusieurs decks:
   - Deck standard
   - Deck mélangé
   - Deck avec multiple paquets (deck_count=6)
   - Deck avec jokers
   - Deck partiel (cartes spécifiques)
3. Pigeage de cartes (`/draw/`)
4. Opérations sur les piles:
   - Ajout de cartes (`/pile/discard/add/`)
   - Liste des cartes (`/pile/discard/list/`)
   - Pigeage depuis une pile (`/pile/discard/draw/`)
   - Mélange d'une pile
5. Retour de cartes au deck (`/return/`)
6. Mélange d'un deck existant
7. Affichage des images (SVG)
8. Gestion d'erreurs (deck inexistant, pas assez de cartes, pile vide, etc.)
9. **Démonstration de concurrence:**
   - Script bash ou programme lançant 50+ requêtes simultanées
   - Montrer l'intégrité des données après les requêtes concurrentes
10. Exécution de `go run -race main.go` sans erreurs

## Grille d'Évaluation

| Critère                                                   | Points |
|-----------------------------------------------------------|--------|
| **Architecture Concurrentielle (35 pts)**                 |        |
| Worker pool fonctionnel (lecteurs/écrivain)               | 10     |
| Cache des decks protégé par `sync.RWMutex`                | 5      |
| Contexte : délai, abandon des jobs expirés                | 5      |
| Arrêt propre du pool, sans fuite de goroutine             | 5      |
| Tests de concurrence, `httptest` et benchmark             | 5      |
| Exécution sans race conditions (`-race`)                  | 5      |
| **Fonctionnalités API (25 pts)**                          |        |
| Endpoints conformes à l'API originale                     | 10     |
| Système de piles complet                                  | 8      |
| Création de decks (multiple, jokers, partiel)             | 4      |
| Images SVG servies correctement                           | 3      |
| **Middlewares et historique (10 pts)**                    |        |
| Délai et identifiant de requête (`WithValue`)             | 4      |
| Récupération de panique                                   | 3      |
| Historique après la réponse (`WithoutCancel`)             | 3      |
| **Base de Données (15 pts)**                              |        |
| Schéma optimisé et justifié                               | 5      |
| Écritures séquentielles, lectures parallèles              | 5      |
| Intégrité des données (transactions)                      | 5      |
| **Qualité du Code (15 pts)**                              |        |
| Respect des conventions Go (gofmt, go vet)                | 3      |
| Structure de projet en paquetages                         | 4      |
| Gestion d'erreurs complète et conforme                    | 4      |
| Documentation (README + ARCHITECTURE)                     | 4      |
| **Total**                                                 | **/100** |


**Date de remise:** 23 octobre 2026  
**Format:** Repository Git + vidéo (lien YouTube/Vimeo)
