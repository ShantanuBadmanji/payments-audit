/**
 * How long a search box waits after the last keystroke before querying the
 * server. Long enough to skip the gaps between keys while someone is still
 * typing a word, short enough to feel immediate once they pause. In-flight
 * requests for superseded text are aborted by React Query (see api/client).
 */
export const SEARCH_DEBOUNCE_MS = 300;
