package render

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/model"
)

// Venues: a page of the type "venue" is a place where events take place, with its address and where it lies; an event
// names it in its field "venue" (a reference to such a page). The event keeps its own name of the place (field
// location, "Town hall, small hall") and, for a place without a page of its own, its own address (field address);
// the venue page gives it the parts of the address, the coordinates and a page to link to. The templates read it with
// Env.Venue and Env.Address, the calendar (ICS) and the structured data (EventLD) as well.

// venueType is the type of the pages of venues, venueField the field of an event that names its venue page.
const (
	venueType  = "venue"
	venueField = "venue"
)

// Venue is a page of a venue as the templates read it:
//
//	{{with .Env.Venue .Model}}<a href="{{$.Env.URL .Model}}">{{.Name}}</a>, {{.Address}}{{end}}
type Venue struct {
	Model *model.Model // the page of the venue
	Name  string       // its title
	// The parts of its address (fields street, postal_code, locality, region, country).
	Street, PostalCode, Locality, Region, Country string
	// Latitude and Longitude are where it lies, in degrees; HasGeo says whether the page gives both.
	Latitude, Longitude float64
	HasGeo              bool
	Website             string // its own website, as the page names it
}

// Address is the postal address in one line, as the site shows it: "Hauptstraße 1, 12345 Lindenhain". The region and
// the country are left out, as people write an address in their own country.
func (v *Venue) Address() string {
	if v == nil {
		return ""
	}
	city := strings.TrimSpace(v.PostalCode + " " + v.Locality)
	switch {
	case v.Street == "":
		return city
	case city == "":
		return v.Street
	}
	return v.Street + ", " + city
}

// MapURL is the address of the venue on OpenStreetMap: at its coordinates, else a search for its address; "" with
// neither.
func (v *Venue) MapURL() string {
	if v == nil {
		return ""
	}
	if v.HasGeo {
		lat, lon := strconv.FormatFloat(v.Latitude, 'f', -1, 64), strconv.FormatFloat(v.Longitude, 'f', -1, 64)
		return "https://www.openstreetmap.org/?mlat=" + lat + "&mlon=" + lon + "#map=17/" + lat + "/" + lon
	}
	query := strings.TrimSpace(strings.Join(nonEmpty(v.Address(), v.Country), ", "))
	if query == "" {
		return ""
	}
	return "https://www.openstreetmap.org/search?query=" + url.QueryEscape(query)
}

// Venue returns the venue of a page: the venue page an event names in its field "venue", or the page itself when it is
// a venue. nil where there is none, where it is not there or not of the type venue, or where the visitor may not see it
// or it is off the net.
func (e *Env) Venue(target any) *Venue {
	pageModel, err := e.resolve(target)
	if err != nil || pageModel == nil {
		return nil
	}
	if pageModel.Type != venueType {
		refs := references(pageModel.Fields[venueField])
		if len(refs) == 0 {
			return nil
		}
		if pageModel, err = e.resolve(refs[0]); err != nil || pageModel == nil || pageModel.Type != venueType {
			return nil
		}
		shown, ok := e.inList(pageModel)
		if !ok {
			return nil
		}
		pageModel = shown
	}
	return venueOf(pageModel)
}

// venueOf reads the venue of a page of the type venue.
func venueOf(pageModel *model.Model) *Venue {
	text := func(name string) string { return strings.TrimSpace(textOf(pageModel.Fields[name])) }
	venue := &Venue{
		Model: pageModel, Name: strings.TrimSpace(pageModel.Title), Street: text("street"),
		PostalCode: text("postal_code"), Locality: text("locality"), Region: text("region"), Country: text("country"),
		Website: text("website"),
	}
	lat, okLat := degrees(pageModel.Fields["latitude"], 90)
	lon, okLon := degrees(pageModel.Fields["longitude"], 180)
	if okLat && okLon {
		venue.Latitude, venue.Longitude, venue.HasGeo = lat, lon, true
	}
	return venue
}

// degrees reads a coordinate: a number (or a text of one) from -limit to limit.
func degrees(value any, limit float64) (float64, bool) {
	var coordinate float64
	switch value := value.(type) {
	case float64:
		coordinate = value
	case int:
		coordinate = float64(value)
	case uint64:
		coordinate = float64(value)
	case int64:
		coordinate = float64(value)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return 0, false
		}
		coordinate = parsed
	default:
		return 0, false
	}
	if math.IsNaN(coordinate) || math.Abs(coordinate) > limit {
		return 0, false
	}
	return coordinate, true
}

// Address returns the address of an event as it shows it: its own (field address), else that of its venue page; ""
// with neither.
func (e *Env) Address(target any) string {
	pageModel, err := e.resolve(target)
	if err != nil || pageModel == nil {
		return ""
	}
	if own := strings.TrimSpace(textOf(pageModel.Fields["address"])); own != "" {
		return own
	}
	return e.Venue(pageModel).Address()
}

// place is the Place of schema.org of an event (its name, location; its address, address, else that of its venue
// page) or of a venue page itself; nil without a name.
func (e *Env) place(pageModel *model.Model) map[string]any {
	venue := e.Venue(pageModel)
	name := strings.TrimSpace(textOf(pageModel.Fields["location"]))
	if pageModel.Type == venueType {
		name = strings.TrimSpace(pageModel.Title)
	}
	if name == "" && venue != nil {
		name = venue.Name
	}
	if name == "" {
		return nil
	}
	out := map[string]any{"@type": "Place", "name": name}
	own := strings.TrimSpace(textOf(pageModel.Fields["address"]))
	switch {
	case pageModel.Type != venueType && own != "":
		out["address"] = own
	case venue != nil:
		if address := postalAddress(venue); address != nil {
			out["address"] = address
		}
	}
	if venue == nil {
		return out
	}
	if venue.HasGeo {
		out["geo"] = map[string]any{
			"@type": "GeoCoordinates", "latitude": venue.Latitude, "longitude": venue.Longitude,
		}
	}
	if public, ok := e.Site.PublicPath(venue.Model.Path); ok && !e.Record(venue.Model) { // a record has no page
		if u := e.Abs(public); u != "" {
			out["url"] = u
		}
	}
	if venue.Website != "" {
		out["sameAs"] = venue.Website
	}
	return out
}

// postalAddress is the PostalAddress of schema.org of a venue; nil when it gives no part of one.
func postalAddress(v *Venue) map[string]any {
	out := map[string]any{"@type": "PostalAddress"}
	for key, value := range map[string]string{
		"streetAddress": v.Street, "postalCode": v.PostalCode, "addressLocality": v.Locality,
		"addressRegion": v.Region, "addressCountry": v.Country,
	} {
		if value != "" {
			out[key] = value
		}
	}
	if len(out) == 1 {
		return nil
	}
	return out
}

// geoLine is the property GEO of the calendar (RFC 5545) for a venue with coordinates; "" without.
func geoLine(v *Venue) string {
	if v == nil || !v.HasGeo {
		return ""
	}
	return fmt.Sprintf("GEO:%s;%s", strconv.FormatFloat(v.Latitude, 'f', 6, 64),
		strconv.FormatFloat(v.Longitude, 'f', 6, 64))
}

// nonEmpty are the texts that are not empty.
func nonEmpty(texts ...string) []string {
	var out []string
	for _, text := range texts {
		if strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}
