// The content area's views, by route.view (see lib/nav.svelte.js). Each takes `route` as its only prop, fills the
// content area and scrolls itself.
import Home from './Home.svelte'
import Albums from './Albums.svelte'
import Artists from './Artists.svelte'
import Songs from './Songs.svelte'
import Playlists from './Playlists.svelte'
import Liked from './Liked.svelte'
import Search from './Search.svelte'
import Album from './Album.svelte'
import Artist from './Artist.svelte'
import Playlist from './Playlist.svelte'
import Shelf from './Shelf.svelte'
import Downloads from './Downloads.svelte'

export const viewComponents = {
  home: Home,
  albums: Albums,
  artists: Artists,
  songs: Songs,
  playlists: Playlists,
  liked: Liked,
  search: Search,
  album: Album,
  artist: Artist,
  playlist: Playlist,
  shelf: Shelf,
  downloads: Downloads,
}
