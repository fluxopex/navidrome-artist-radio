# Artist Radio for Navidrome

A [Navidrome](https://www.navidrome.org) plugin that makes artist radio stick to the artist. By default, half the
songs are by the artist you picked and half are by similar artists, all from your own library. You can change the
balance.

It works in any app that uses Navidrome's radio, with nothing to set up in the app.

## Why

Navidrome builds radio from similar artists and top songs. When it can't find enough of them, it fills the rest
with random songs that share a genre, so a radio can end up mostly unrelated artists. This plugin fills the whole
radio itself, from the artist and the similar artists your metadata agents list.

## Requirements

- Navidrome 0.65.0 or later
- A metadata agent that lists similar artists, for example
  [Apple Music](https://github.com/navidrome/apple-music-plugin). Without one, radio plays only the artist you picked

## Install

1. Download `artist-radio.ndp` from the [releases page](https://github.com/fluxopex/navidrome-artist-radio/releases).
   Keep the file name, because Navidrome uses it as the plugin's ID.
2. Copy it to Navidrome's `plugins` folder, inside the data folder.
3. Put `artist-radio` first in the `Agents` option, before the agent that lists similar artists:

   ```
   ND_AGENTS=artist-radio,apple-music,deezer
   ```

4. Restart Navidrome, then open **Settings > Plugins > Artist Radio**.
5. Allow all users, then enable the plugin. It builds each radio as the person listening, so it does nothing for
   users it can't access.

To update it, replace the file, choose **Rescan** under **Settings > Plugins**, then enable the plugin again. Navidrome
turns a plugin off when its file changes, and keeps its settings.

To remove it, disable the plugin and take `artist-radio` out of `Agents`.

## Settings

![The plugin's settings page in Navidrome](docs/settings.png)

| Setting | Default | What it does |
|---|---|---|
| Chosen artist (%) | 50 | Share of songs by the artist you picked. The rest come from similar artists |
| Song choice | balanced | `balanced` favours top songs, favourites, high ratings and most played songs. `popular` puts top songs first. `random` treats every song equally |
| Similar artists | 20 | How many similar artists in your library to draw from |
| Songs per similar artist | 4 | Most songs from any one similar artist, unless the radio would run short |
| Favour closer artists | on | Plays more songs by the most similar artists. The closest is three times as likely as the last |
| Widen when short | on | Uses similar artists of the similar artists when there aren't enough songs |
| Stay on artist | on | Keeps using the artist you picked when an app asks for more songs during artist radio |
| Avoid repeats | on | Makes songs from the last week's radios less likely |
| Song radio | on | Builds radio started from a song the same way, using that song's artist |
| Album radio | on | Builds radio started from an album the same way, using the album's artist |
| Skip versions | empty | Skips songs marked with these words, such as `live, remix, intro`. Looks in brackets, after a dash, or at a whole title, so `live` skips "Song (Live)" but not "Live and Learn" |

Songs you rated 1 star never play. A song that's on several albums counts once. If you have several versions of a song,
such as studio and live, a radio plays one of them and uses the others only when it would run short.

## Good to know

- **Small libraries.** When the library can't fill a radio, Navidrome adds its own picks. Those can include songs
  this plugin would skip.
- **Stay on artist** lasts until six hours after the last request. Until then, radio started from a song that the
  artist radio just played also uses the original artist. Starting radio from another artist or their songs ends it.
- **Playlist and genre mixes.** Navidrome builds these from song radio, so they change too. Turn off Song radio to
  keep them as they were.
- **Sound-analysis plugins.** If another plugin gives you song radio, turn off Song radio here to keep it.
- **First radio for an artist.** It can take a few seconds while Navidrome looks the artist up. Later ones are quick.
- **Busy metadata agents.** If your only metadata agent is refusing requests when you first open an artist or start
  their radio, Navidrome can store "no similar artists" for a day, and radio plays only that artist until then. A
  second agent in `Agents` makes that less likely.
- **Similar albums.** Some apps list similar albums by asking for album radio. The songs in those answers count as
  recent, even though they weren't played.
- **Players.** Navidrome may list `artist-radio` as a player for each listener. That's the plugin reading the library.

## Privacy

The plugin only talks to your Navidrome server and only reads from the library. It stores, on your server:

- each artist's top songs, for a week
- the last 500 songs it sent to each listener, for a week
- each listener's current artist radio, for six hours

Listeners are stored under a hash, not their user name.

## Troubleshooting

| Problem | What to check |
|---|---|
| Radio hasn't changed | `artist-radio` is first in `Agents`, and the plugin is enabled |
| The log says "No radio built, because the plugin has no access to this listener" | Allow all users in the plugin's settings |
| Only the chosen artist plays | The artist's page in Navidrome shows similar artists that are in your library |

With `ND_LOGLEVEL=debug`, Navidrome's log shows a line for each radio: the artist, how many songs and similar
artists it used, and how long it took.

## Development

Needs Go 1.25 or later and `zip`.

| Command | What it does |
|---|---|
| `make format` | Format the code |
| `make test` | Run the tests |
| `make package-dev` | Build `artist-radio.ndp` |
| `make package-release` | Build `artist-radio.ndp` and its checksum |
| `make verify` | Run every check except the integration tests |
| `make integration` | Test against real Navidrome servers, with a made-up library. Downloads Navidrome the first time |

## Licence

GPL-3.0. See [LICENSE](LICENSE).
