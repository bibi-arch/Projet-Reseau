# Architecture

## Vue d'ensemble

Voici le chemin que suit une requête dans le serveur :

```
Client -> Recover -> Timeout (2 s) -> RequestID -> ServeMux -> handler
                                                                  |
                       cache des decks (RWMutex) <---------------+  deck inconnu : refusé tout de suite
                                                                  |
                                          tâche (contexte + channel de réponse)
                                                                  |
                              +-----------------------------------+------------------+
                              |                                                      |
                              v                                                      v
                      channel des lectures                                 channel des écritures
                      1 à 3 workers lecteurs                               1 seul worker écrivain
                              |                                                      |
                              +--------------------> SQLite (WAL) <------------------+
                                                                  |
handler <-- select { réponse | ctx.Done() } <---------------------+
   |
   +--> réponse JSON
   +--> goroutine d'historique (WithoutCancel + 5 s) --> tâche d'écriture
```

J'ai séparé le code en quatre paquetages :

- `handlers` : tout ce qui touche à HTTP (routes, middlewares, réponses JSON) ;
- `database` : le worker pool, le cache et toutes les requêtes SQL ;
- `models` : les types partagés et les erreurs sentinelles ;
- `utils` : les codes de cartes, la lecture des paramètres et les identifiants.

J'ai fait attention à ce qu'il n'y ait aucun SQL dans `handlers` et que `database` ne sache rien de HTTP. Un handler valide les paramètres, vérifie le cache, appelle une seule méthode du pool et renvoie le résultat.

## Schéma de la base de données

```sql
decks      (id TEXT PK, deck_count, shuffled, jokers_enabled)
cards      (id PK, deck_id FK decks, code, value, suit, position, state 'deck' ou 'drawn')
piles      (id PK, deck_id FK decks, name, UNIQUE(deck_id, name))
pile_cards (id PK, pile_id FK piles, card_id FK cards UNIQUE, position)
historique (id PK, timestamp, request_id, operation, deck_id)
```

### Une ligne par carte

J'ai choisi de mettre une ligne par carte physique dans `cards`. Par exemple, un deck de 6 paquets a 312 lignes. Comme ça, les six as de pique sont six cartes différentes, chacune avec son propre état. Quand on pige une carte, je change seulement son état. Je ne supprime jamais la ligne, ce qui permet de la retourner au deck plus tard.

### L'ordre des cartes

L'énoncé demande que l'ordre soit fixé à la création et au mélange, et pas au moment de piger. C'est pour ça que j'ai ajouté la colonne `position`. Quand on crée un deck, les positions suivent l'ordre neuf, ou un ordre mélangé avec `rand.Shuffle`. Quand on mélange un deck, je change les positions des cartes qui existent déjà.

Pour piger, je prends les `count` cartes avec les plus petites positions qui sont encore dans le deck (`ORDER BY position LIMIT ?`). Il n'y a donc jamais de hasard au moment de piger. Une carte retournée au deck reçoit `MAX(position) + 1`, ce qui la met en dessous.

### Où peut être une carte

Une carte peut être à trois endroits :

- dans le deck : `state = 'deck'` ;
- dans la main du joueur : `state = 'drawn'` et pas de ligne dans `pile_cards` ;
- dans une pile : `state = 'drawn'` et une ligne dans `pile_cards`.

Avec ce système, une carte doit obligatoirement avoir été pigée avant d'aller dans une pile. J'ai mis `card_id` en `UNIQUE` dans `pile_cards` pour que la base elle-même empêche une carte d'être dans deux piles. Ça rend aussi le déplacement d'une pile à une autre très simple : c'est juste un `INSERT ... ON CONFLICT (card_id) DO UPDATE`.

Dans une pile, `pile_cards.position` donne l'ordre. Le dessus est la plus grande position (`draw/` et `draw/top/`) et le dessous la plus petite (`draw/bottom/`).

Pour les piles, `UNIQUE(deck_id, name)` fait qu'une pile appartient à un seul deck. Comme une pile doit être créée automatiquement la première fois qu'on l'utilise, je fais un `INSERT ... ON CONFLICT DO NOTHING` avant chaque ajout.

### Index

J'ai ajouté un index pour chaque requête que le serveur fait souvent :

- `cards(deck_id, state, position)` : c'est le plus important. Il sert à piger, parce que le filtre et le tri se font directement dans l'index, sans tri en mémoire. Il sert aussi à compter les cartes qui restent sans lire la table.
- `cards(deck_id, code)` : pour retrouver une carte à partir de son code (ajout dans une pile, retour au deck).
- `pile_cards(pile_id, position)` : pour lister une pile dans l'ordre et piger le dessus ou le dessous.
- `piles(deck_id)` et `pile_cards(pile_id)` : pour compter les cartes de chaque pile d'un deck.
- `historique(deck_id)` : pour chercher l'historique d'un deck.

Je garde aussi `value` et `suit` dans la table, même si on pourrait les recalculer à partir du code. Ça me permet de construire les réponses directement à partir des lignes. Seule l'URL de l'image est calculée dans le handler, parce qu'elle dépend de l'option `-base-url`.

### Options de connexion

Dans `InitDB`, j'ouvre la base avec ces options :

- `journal_mode=WAL` : les lectures peuvent continuer pendant qu'une écriture est en cours.
- `synchronous=NORMAL` : en mode WAL, un `COMMIT` n'a plus besoin de forcer l'écriture sur le disque (fsync), alors les écritures sont beaucoup plus rapides. La base reste cohérente. Le pire qui peut arriver, c'est de perdre les dernières transactions si l'ordinateur perd le courant.
- `foreign_keys=on`.
- `_txlock=immediate` : l'écrivain prend le verrou dès le `BEGIN`. Sinon, une transaction pourrait commencer en lecture et échouer avec `database is locked` au moment d'écrire.
- `SetMaxOpenConns(lecteurs + 1)` : une connexion par worker, pas plus.

### Injections SQL

Toutes les valeurs (identifiants, codes de cartes, positions) sont passées avec des `?`. Le seul texte SQL qui change, c'est le nombre de `?` dans les listes `IN (?, ?, ...)` et `VALUES (?, ?), ...`, selon le nombre de cartes. Je ne colle jamais une valeur qui vient de la requête directement dans le SQL.

## Worker pool

Le pool est dans `database/pool.go`. Il a deux channels :

- `reads`, lu par 1 à 3 workers lecteurs ;
- `writes`, lu par **un seul** worker écrivain.

Chaque channel peut contenir 64 tâches en attente.

### Pourquoi les lectures peuvent être parallèles, mais pas les écritures

En mode WAL, une lecture voit une « photo » cohérente de la base et ne prend pas le verrou d'écriture. On peut donc avoir plusieurs lectures et une écriture qui avancent en même temps sans problème.

Par contre, SQLite n'a qu'un seul verrou d'écriture pour toute la base. Si deux connexions essaient d'écrire en même temps, la deuxième doit attendre, et elle finit par recevoir `database is locked`. Avec un seul worker écrivain, les écritures attendent leur tour dans le channel du côté de Go, au lieu de se battre pour le verrou de SQLite.

### Une opération = une tâche = une transaction

Chaque endpoint qui modifie la base (création, pige, mélange, piles, retour, historique) est une seule `WriteFunc`, exécutée entre `BeginTx` et `Commit`. Le `Rollback` est fait avec un `defer`, alors il s'exécute automatiquement s'il y a une erreur ou une panique.

C'est important pour éviter les race conditions : la vérification (« est-ce qu'il reste assez de cartes ? ») et la modification se font dans la même transaction, par le seul écrivain. Deux piges en même temps ne peuvent donc jamais prendre la même carte du dessus. Si j'avais séparé ça en deux tâches (une lecture, puis une écriture), une autre pige aurait pu passer entre les deux.

### Le channel de réponse

Pour chaque tâche, `submit` crée un `chan DBResponse` avec un tampon de 1. Grâce au tampon, le worker peut toujours déposer sa réponse sans bloquer, même si le handler est déjà parti à cause du timeout. Sans tampon, le worker resterait bloqué pour toujours sur l'envoi, et ce serait une fuite de goroutine.

### Paniques dans un worker

Si un worker panique, tout le programme s'arrête, et le middleware `Recover` ne peut rien faire parce que la panique n'arrive pas dans la goroutine du handler. Pour ça, `execute` fait son propre `recover` et transforme la panique en `ErrInternalServer`.

### Erreurs

Les erreurs prévues par l'API (celles pour lesquelles `models.IsAPIError` répond vrai) sont renvoyées telles quelles. Toutes les autres erreurs de `database/sql` sont enveloppées dans `ErrDatabase`, ce qui donne `"Database error"` dans la réponse.

### Arrêt propre

`Close()` ferme les deux channels une seule fois (avec `sync.Once`) et attend que les workers aient fini (avec un `sync.WaitGroup`). Chaque worker termine les tâches qui étaient déjà dans le channel, puis sa boucle `range` s'arrête toute seule.

Dans `main`, l'ordre d'arrêt est : `server.Shutdown`, puis `handler.Wait()` (pour les goroutines d'historique), puis `pool.Close()`, et enfin `db.Close()`. L'ordre est important : si je fermais le pool avant que l'historique ait fini, une goroutine d'historique pourrait envoyer une tâche dans un channel fermé, ce qui cause une panique.

## Cheminement du contexte

1. **Middleware `Timeout`** : crée `context.WithTimeout(r.Context(), 2s)`. C'est ce contexte qui est utilisé par tout le reste.
2. **Middleware `RequestID`** : ajoute l'identifiant de la requête avec `context.WithValue`. La clé a un type privé `contextKey`, pour qu'un autre paquetage ne puisse pas utiliser la même clé par accident.
3. **Handler** : passe `r.Context()` au pool, par exemple `pool.Draw(r.Context(), ...)`.
4. **`submit`** : fait un `select` entre l'envoi dans le channel et `ctx.Done()`, puis un autre entre le channel de réponse et `ctx.Done()`. Si le délai expire, le handler répond tout de suite `"Request timeout"` (503) sans attendre le worker. Le contexte est mis dans la tâche (`DBRequest.Ctx`). Normalement, on ne met pas un contexte dans une struct, mais ici c'est la seule façon de le faire passer dans le channel jusqu'au worker.
5. **Worker** : vérifie `ctx.Err()` avant de commencer et ignore la tâche si le contexte est déjà expiré. Sinon, il utilise `BeginTx(ctx)`, `QueryContext` et `ExecContext`, ce qui permet à SQLite d'arrêter la requête si le contexte expire pendant l'exécution.
6. **Historique** : la goroutine utilise `context.WithoutCancel(r.Context())`. Ça garde l'identifiant de la requête, mais le contexte n'est pas annulé quand le handler a fini. J'ajoute ensuite `context.WithTimeout(..., 5s)` pour que la goroutine ne puisse jamais rester bloquée.

Pour tester tout ça, `TestRequestTimeout` bloque l'écrivain avec une tâche qui attend. Le test vérifie que la requête suivante reçoit un 503 après son délai, et que sa tâche n'a jamais été exécutée (la carte est encore dans le deck).

## Concurrence et race conditions

Voici les données partagées entre plusieurs goroutines et comment je les protège :

| Donnée partagée | Ce qui pourrait arriver | Protection |
|---|---|---|
| Cache des decks (`map`) | une requête lit pendant qu'une création écrit : `fatal error: concurrent map read and map write` | `sync.RWMutex` |
| Compteur des identifiants de requête | deux `n++` en même temps donnent le même identifiant à deux requêtes | `atomic.Uint64` |
| Cartes d'un deck dans la base | deux piges prennent la même carte du dessus | un seul écrivain et une transaction par opération |
| Goroutines d'historique et `Close()` | envoi dans un channel fermé | un `sync.WaitGroup` à part, attendu avant `Close()` |
| Channel de réponse | le worker bloque si le handler est déjà parti | tampon de 1 |
| Résultats dans les tests | plusieurs goroutines remplissent la même slice | `sync.Mutex`, ou une case différente par goroutine |

Ces endroits sont aussi expliqués en commentaire dans le code. Tous les tests passent avec `go test -race ./...`, et le serveur roule sans problème avec `go run -race main.go`.

## Cache des decks et choix du `sync.RWMutex`

Le cache (`DeckCache`, dans `database/cache.go`) garde `deck_id -> deck_count`. Il est chargé au démarrage avec une tâche de lecture. Ensuite, j'y ajoute chaque nouveau deck **après le `Commit`** de sa création, pour qu'un deck ne soit jamais dans le cache avant d'exister vraiment dans la base. Les handlers l'utilisent pour refuser tout de suite, sans passer par la base, un deck qui n'existe pas (`"Deck not found"`) ou une opération de pile sur un deck multiple.

J'ai choisi un `sync.RWMutex` plutôt qu'un `sync.Mutex` parce que la `map` est lue à chaque requête, mais modifiée seulement quand on crée un deck. Avec un `Mutex` normal, toutes les requêtes devraient attendre leur tour juste pour lire, ce qui ralentirait tout pour rien. Avec le `RWMutex`, plusieurs requêtes peuvent faire `RLock` en même temps, et c'est seulement l'ajout (`Lock`) qui bloque les autres. C'est exactement le cas où il y a beaucoup de lectures et peu d'écritures. J'ai aussi fait attention à garder le verrou seulement le temps d'accéder à la `map`, sans jamais appeler la base pendant ce temps.

`TestDeckCacheConcurrentAccess` fait 100 ajouts et 100 lectures en même temps. Pour vérifier que le test sert à quelque chose, j'ai enlevé le `RLock`/`RUnlock` dans `Check`, et `go test -race` a bien détecté la race condition.

## Famine (starvation)

Avec un `RWMutex`, le problème classique, c'est que des lecteurs qui se suivent sans arrêt empêchent l'écrivain de passer. Le `sync.RWMutex` de Go règle déjà ça : dès qu'une goroutine appelle `Lock`, les nouveaux `RLock` doivent attendre que l'écrivain soit passé. Une création de deck attend donc au maximum la fin des lectures déjà commencées, et ces lectures sont très courtes.

Pour le reste du serveur, il n'y a pas de famine non plus :

- Les tâches attendent dans des channels, qui fonctionnent comme des files : la première arrivée est la première traitée. Une tâche ne peut pas se faire dépasser indéfiniment.
- Les lectures et les écritures ont chacune leur channel et leurs workers. Beaucoup d'écritures ne bloquent pas la liste d'une pile, et beaucoup de lectures ne ralentissent pas l'écrivain.
- Dans `submit`, j'attends la réponse et `ctx.Done()` dans le même `select`, sans `select` imbriqué avec un `default` qui donnerait la priorité à un des deux.
- Si le serveur est surchargé longtemps, une requête attend au maximum son délai (2 s) et répond `"Request timeout"`, au lieu d'attendre son tour pour toujours.

## Historique

Chaque opération qui modifie des données et qui réussit est ajoutée dans la table `historique` (heure, identifiant de requête, opération, `deck_id`). Je l'écris **après** avoir envoyé la réponse, dans une goroutine lancée avec `WaitGroup.Go` qui envoie une tâche d'écriture au pool. Cette goroutine a son propre `recover`, parce qu'aucun middleware ne pourrait attraper une panique à cet endroit. L'heure enregistrée est celle de l'opération, et pas celle de l'insertion dans la table. Les lectures (`/pile/.../list/`) ne sont pas ajoutées à l'historique.

## Optimisations

Pour maximiser le nombre de requêtes en même temps, j'ai surtout essayé de garder l'écrivain occupé le moins longtemps possible, puisque c'est lui le goulot d'étranglement :

- Les paramètres et les codes de cartes sont validés dans le handler, avant d'envoyer la tâche. Le mélange se fait en mémoire avec `rand.Shuffle`. Comme ça, l'écrivain n'attend que SQLite.
- Pour créer un deck, j'insère toutes les cartes avec un seul `INSERT ... VALUES (...), (...)`, par groupes de 500 lignes. Pour un mélange, je mets à jour toutes les positions avec un seul `UPDATE ... FROM (VALUES ...)`. Sans ça, il faudrait de 52 à 1080 requêtes.
- Un deck inconnu ou une pile sur un deck multiple sont refusés par le cache, sans créer de tâche.
- Avec l'index `(deck_id, state, position)`, piger et compter les cartes qui restent n'ont besoin que de l'index (voir la section sur le schéma).
- `synchronous=NORMAL` en mode WAL : un `COMMIT` sans fsync.
- La liste d'une pile est une seule requête SQL exécutée par un lecteur. Elle voit donc une photo cohérente de la base, sans transaction et sans prendre le verrou d'écriture.
- `/new/draw/` crée le deck et pige dans une seule transaction.
- L'historique est écrit après la réponse, donc il ne la ralentit pas.
- Je garde une connexion ouverte par worker (`SetConnMaxLifetime(0)`).

Au final, j'obtiens environ 4 800 requêtes HTTP par seconde pour 300 piges en même temps sur le même deck, et environ 88 µs par pige dans le benchmark (voir le README pour les détails).
