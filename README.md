# Artist Radio for Navidrome

A Navidrome plugin that builds artist radio from two sources you can balance: songs by the artist you
picked, and songs in your library by similar artists. The similar artists come from the metadata agents
you already use, such as the Apple Music plugin.

**Status:** in development. This version installs and shows its settings, but doesn't build radio yet.

## Requirements

- Navidrome 0.65.0 or later
- A metadata agent that lists similar artists, for example [Apple Music](https://github.com/navidrome/apple-music-plugin)

## Settings

| Setting | Default | What it does |
|---|---|---|
| Chosen artist (%) | 50 | Share of songs by the artist you picked. The rest come from similar artists |
| Similar artists | 20 | How many similar artists in your library to draw from |
| Songs per similar artist | 4 | Most songs from any one similar artist, unless the radio would run short |
| Song choice | balanced | `balanced` favours popular, favourite and most played songs. `popular` puts top songs first. `random` treats every song equally |
| Widen when short | on | Uses similar artists of the similar artists when there aren't enough songs |
| Song radio | on | Builds radio started from a song the same way, using that song's artist |

## Install

1. Build `artist-radio.ndp` with `make package-dev`.
2. Copy it to Navidrome's `plugins` folder, inside the data folder.
3. Put `artist-radio` first in `ND_AGENTS`, before the agent that lists similar artists:
   `ND_AGENTS=artist-radio,apple-music,deezer`
4. Restart Navidrome, then open Settings > Plugins > Artist Radio. Allow all users and enable it.

## Development

Needs Go 1.25 or later and `zip`.

| Command | What it does |
|---|---|
| `make format` | Format the code |
| `make test` | Run the tests |
| `make package-dev` | Build `artist-radio.ndp` |
| `make verify` | Run every check |

## Licence

GPL-3.0. See [LICENSE](LICENSE).
