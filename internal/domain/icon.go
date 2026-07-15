package domain

// Icon is a single icon entry from the Icons8 API.
type Icon struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IconResponse is one page of the icon-list endpoint response.
type IconResponse struct {
	Success bool   `json:"success"`
	Icons   []Icon `json:"icons"`
}

// IconStylePack is a single downloadable icon style pack. The Icons8 API calls
// these "platforms" on the wire; "icon style pack" is the domain term. APICode
// is the value passed as the icon-list "style" query parameter; Title is the
// human-readable name used for the download directory. The JSON tags match the
// wire format exactly and must not change (they feed the response decode and the
// cache key).
type IconStylePack struct {
	APICode    string `json:"apiCode"`
	Title      string `json:"title"`
	TotalIcons int    `json:"totalIcons"`
}

// IconStylePackResponse is one page of the style-packs endpoint response. Only
// the fields the tool reads are declared; encoding/json ignores the rest.
type IconStylePackResponse struct {
	Success bool            `json:"success"`
	Docs    []IconStylePack `json:"docs"`
	Pages   int             `json:"pages"`
}
