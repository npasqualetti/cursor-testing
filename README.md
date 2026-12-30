# Riftbound Bulk Sorter

A Windows desktop app for logging Riftbound bulk cards by typing their collector number.

## Card codes

Type the card's collector number followed by one digit for its set:

| Code | Card |
| --- | --- |
| `0041` | Cleave (Origins #004) |
| `1361` | Pit Rookie (Origins #136) |
| `0673` | Ruined Rex (Unleashed #067) |
| `1044` | Tail-Cloaked Matriarch (Vendetta #104) |
| `138a5` | Seraphine - Not Alone, alternate art (Radiance #138a) |
| `SP35` | Radiance special art #SP3 |

Sets are numbered in release order: 1 Origins, 2 Spiritforged, 3 Unleashed, 4 Vendetta, 5 Radiance, 6 Legacy. Proving Grounds cards use 8, because they were released with Origins.

## Controls

- **Enter** adds one copy of the shown card. **Delete** removes one.
- **.** or **Backspace** clears the code. The code also clears 1.5 seconds after you stop typing.
- **/** finds a card by name.
- **F** opens folders. Copies in a subfolder also count toward Master Bulk.
- **L** shows the folder's list and writes it to a text file in the `qty Name [SET] number` format used by TCGplayer's mass entry. The file path is copied to the clipboard.

## List order

Each card you add becomes its own entry at the top of the list, so the list follows the order of the cards in your box. A second copy of a card gets a new entry instead of being merged with the earlier one.

In the list, **Up** and **Down** select an entry, and **Left** and **Right** lower or raise its quantity. Lowering an entry to zero removes it.

## Decks

The Decks tab compares your bulk with the Best Of and top deck lists published for Regional Qualifiers and Regional Championships. Lists are ranked by recent placement and by how popular that legend has been. The tab also shows how many copies you can build, saving a deck image when a list is complete and a want-to-buy list when cards are missing. Adding or removing cards updates the recommendations.

## Data

Card data and prices come from [riftbound.gg](https://riftbound.gg/prices/?sortby=name). Event deck lists come from the official Riftbound news posts. The app downloads both when it starts and once every hour while it is open. Bundled snapshots let it work offline.

Everything is stored in SQLite at `%LOCALAPPDATA%\RiftboundBulkSorter\riftbound.db`. Exports and cached card images are kept in the same folder.

## Build

Requires Go 1.26 or later.

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/RiftboundBulkSorter.exe .
```

The executable uses the Microsoft Edge WebView2 Runtime, which is included with Windows 11 and current Windows 10.

On other systems, `go run .` prints a local URL you can open in a browser.

To refresh the bundled card snapshot, run `go run ./cmd/gencatalog`.

The app icon is `winres/icon.png`. After changing it, regenerate the embedded resource with `go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64`.
