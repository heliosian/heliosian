package db

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"heliosian/internal/cells"
	"heliosian/internal/serve"
)

type schema = map[string]any

var kindNames = map[Kind]string{
	Text: "text", Enum: "enum", ID: "id", Ref: "ref", Bool: "bool", Int: "int", Money: "money",
	Float: "float", Date: "date", Moment: "moment", Blob: "blob", Order: "order", Email: "email", URL: "url", Words: "words",
}

func component(name string) schema {
	return schema{"$ref": "#/components/schemas/" + name}
}

func prefixOf(table string) string {
	t, ok := Lookup(table)
	if !ok {
		return ""
	}
	id, _ := t.Column("id")
	return id.Prefix
}

func idPattern(prefix string) string {
	return "^" + regexp.QuoteMeta(prefix) + "[" + idAlphabet + "]{" + strconv.Itoa(randomLength) + "}$"
}

func cellSchema(c Column) schema {
	out := schema{"type": "string", "x-kind": kindNames[c.Kind]}
	notes := []string{c.Description}
	switch c.Kind {
	case Enum:
		out["enum"] = append([]string{""}, c.ValueNames()...)
		described := map[string]string{}
		for _, value := range c.Values {
			described[value.Name] = value.Description
		}
		out["x-enumDescriptions"] = described
	case ID:
		out["pattern"] = idPattern(c.Prefix)
		out["readOnly"] = true
		if c.Name == "id" {
			notes = append(notes, "Minted by the server.")
		} else {
			notes = append(notes, "A token minted by the server.")
		}
	case Ref:
		if c.Target == "" {
			notes = append(notes, "The ID of a row in any table.")
			break
		}
		out["x-relation"] = c.Target
		out["pattern"] = "^$|" + idPattern(prefixOf(c.Target))
		notes = append(notes, "A "+c.Target+" ID.")
	case Bool:
		out["enum"] = []string{"", "Yes", "No"}
	case Int:
		out["pattern"] = `^[0-9]*$`
	case Money:
		out["pattern"] = `^$|^[0-9]+(\.[0-9]{1,2})?$`
	case Float:
		notes = append(notes, "A decimal number.")
	case Date:
		out["examples"] = []string{"2026-09-24"}
	case Moment:
		out["examples"] = []string{"2026-09-24", "2026-09-24 16:00", "2026-09-24 16:00:05"}
		notes = append(notes, "A day, or a day and a time to the minute or the second, in the school's time zone.")
	case Blob:
		notes = append(notes, "An object's name in the media bucket: content/ and the SHA-256 of its bytes.")
	case Order:
		notes = append(notes, "An order key: rows sort by it.")
	case Email:
		out["format"] = "email"
	case URL:
		out["format"] = "uri"
	case Words:
		out["examples"] = []string{`[["hummingbirds","hummingbirds-parents"],["parent-ed"]]`}
		notes = append(notes, "A JSON list of lists of words, each a group's slug or going.")
	}
	if c.Required {
		out["x-required"] = true
		notes = append(notes, "Required.")
	}
	if c.Default != "" {
		out["default"] = c.Default
		notes = append(notes, "An insert that leaves it blank gets "+c.Default+".")
	}
	if c.Generated {
		out["readOnly"] = true
		out["x-generated"] = true
		notes = append(notes, "Generated from the row's other columns, never stored.")
	}
	if c.Made {
		notes = append(notes, "Written by the server or a super admin alone.")
	}
	if c.Private {
		out["x-private"] = true
		notes = append(notes, "Private: answered in import mode alone.")
	}
	out["description"] = strings.Join(notes, " ")
	return out
}

func tableSchema(t Table) schema {
	properties := schema{}
	order := []string{}
	for _, c := range t.Columns {
		properties[c.Name] = cellSchema(c)
		order = append(order, c.Name)
	}
	out := schema{
		"type":         "object",
		"properties":   properties,
		"x-columns":    order,
		"x-sheet":      t.Sheet,
		"x-unique":     slices.Clone(t.Unique),
		"x-distinct":   slices.Clone(t.Distinct),
		"x-generated":  t.Generated,
		"x-appendOnly": t.AppendOnly,
		"description":  t.Description,
	}
	if t.Generated {
		out["description"] = t.Description + " Generated: worked out from other tables, never stored or written."
	}
	return out
}

func tableNames() []string {
	out := []string{}
	for _, t := range Tables {
		out = append(out, t.Name)
	}
	return out
}

func answers(description, name string) schema {
	return schema{"description": description, "content": schema{"application/json": schema{"schema": component(name)}}}
}

func failure(description string) schema {
	return schema{"description": description, "content": schema{"text/plain": schema{"schema": schema{"type": "string"}}}}
}

func jsonBody(required []string, properties schema) schema {
	return schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
		"type":       "object",
		"required":   required,
		"properties": properties,
	}}}}
}

func object(description string, required []string, properties schema) schema {
	return schema{"description": description, "content": schema{"application/json": schema{"schema": schema{
		"type":       "object",
		"required":   required,
		"properties": properties,
	}}}}
}

func refusals(out schema) schema {
	out["401"] = failure("A bearer token this server did not issue, has expired, or was signed out.")
	out["403"] = failure("The caller is in no person's row, a spoof by someone who is not a super admin, or a write the policies refuse.")
	out["413"] = failure("The body is too large.")
	out["415"] = failure("The body is neither of the types this takes.")
	return out
}

func spec() schema {
	schemas := schema{}
	resources := schema{}
	examples := schema{}
	for _, t := range Tables {
		schemas[t.Name] = tableSchema(t)
		resources[t.Name] = schema{"type": "object", "additionalProperties": component(t.Name)}
		examples[t.Name] = schema{"summary": t.Name, "value": "(from " + t.Name + " (limit 20))"}
	}
	tables := tableNames()
	cell := schema{"type": []string{"string", "number", "boolean"}, "description": "Text, a number, or true/false for a yes/no; \"\" blanks it."}
	schemas["Answer"] = schema{
		"type":     "object",
		"required": []string{"now", "query", "result", "resources"},
		"properties": schema{
			"now":       schema{"type": "string", "description": "The school's time as the query saw it.", "examples": []string{"2026-09-24 16:00:05"}},
			"query":     schema{"type": "string", "description": "The query in canonical text."},
			"result":    schema{"type": "array", "items": schema{"type": "string"}, "description": "The IDs the query answers, in order."},
			"resources": schema{"type": "object", "properties": resources, "description": "Every row reached, the result's and its includes', by table then ID, each as the reader may see it."},
		},
	}
	schemas["Query"] = schema{
		"type":        "array",
		"minItems":    2,
		"prefixItems": []schema{{"const": "from"}, {"type": "string", "enum": tables}},
		"description": `The language written as JSON: each bracket a list, its operator's name first, as in ["from", "ALIAS", ["where", ["=", {"n": "alias"}, "spring-fair"]], ["columns", "target"]]. A string is a string value, except where only a name may stand: the table after from, exists, count and select (with its column, as "MEMBER.person"), sum's path and table, and everything in order, include and columns. {"n": "name"} is a name, a path or @name anywhere. A number is a number, and true and false are themselves.`,
	}
	schemas["Queries"] = schema{
		"type":     "object",
		"required": []string{"queries"},
		"properties": schema{"queries": schema{
			"type":                 "object",
			"description":          "Queries by name, each in the language as a string or as JSON, run together as one reader so they share what they work out.",
			"additionalProperties": schema{"oneOf": []schema{{"type": "string"}, component("Query")}},
		}},
	}
	schemas["Answers"] = schema{
		"type":     "object",
		"required": []string{"now", "results", "resources"},
		"properties": schema{
			"now":       schema{"type": "string", "description": "The school's time as the queries saw it."},
			"results":   schema{"type": "object", "additionalProperties": schema{"type": "array", "items": schema{"type": "string"}}, "description": "Each query's IDs, in order, by its name."},
			"resources": schema{"type": "object", "properties": resources, "description": "Every row any of them reached, once, by table then ID, with every column any of them answered."},
		},
	}
	schemas["Batch"] = schema{
		"type":     "object",
		"required": []string{"batch"},
		"properties": schema{"batch": schema{"type": "array", "items": schema{"oneOf": []schema{
			{"type": "object", "title": "insert", "required": []string{"insert", "row"}, "properties": schema{
				"insert": schema{"type": "string", "enum": tables},
				"as":     schema{"type": "string", "description": "Names the new row for later writes in the batch, as @name."},
				"row":    schema{"type": "object", "additionalProperties": cell},
			}},
			{"type": "object", "title": "set", "required": []string{"set", "cells"}, "properties": schema{
				"set":   schema{"type": "string", "description": "The row's ID, or @name."},
				"cells": schema{"type": "object", "additionalProperties": cell},
			}},
			{"type": "object", "title": "delete", "required": []string{"delete"}, "properties": schema{
				"delete": schema{"type": "string", "description": "The row's ID, or @name."},
			}},
		}}}},
	}
	schemas["Written"] = schema{"type": "object", "properties": schema{"result": schema{"type": "array", "items": schema{"type": "string"}, "description": "The ID each write touched."}}}
	schemas["Empty"] = schema{"type": "object"}
	schemas["Places"] = schema{"type": "object", "properties": schema{"soldOut": schema{"type": "array", "items": schema{"type": "string"}, "description": "The sold-out tickets' IDs."}}}
	schemas["Stored"] = schema{"type": "object", "properties": schema{
		"result": schema{"type": "array", "items": schema{"type": "string"}},
		"hash":   schema{"type": "string", "description": "The SHA-256 of the stored file."},
	}}
	schemas["Fetched"] = schema{"type": "object", "properties": schema{
		"result": schema{"type": "array", "items": schema{"type": "string"}},
		"hash":   schema{"type": "string", "description": "The SHA-256 of the content, when the body was kept."},
		"fetch":  schema{"type": "string", "enum": []string{"gone", "sign_in", "refused"}, "description": "What fetch was set to, when it was."},
		"why":    schema{"type": "string", "description": "Why fetch was set."},
	}}
	schemas["SearchRef"] = schema{"type": "object", "required": []string{"extract", "document", "terminal", "name", "summary"}, "properties": schema{
		"extract":          schema{"type": "string", "description": "The extract that matched."},
		"document":         schema{"type": "string", "description": "The document its text was read from: an attachment, an image, a linked page, an email's body, or the email or file itself."},
		"source":           schema{"type": "string", "description": "How that document stands to its email or file, as the search input says it: attached file, email body, image shown in the email, linked from the email, with its type and any file name, link text and address. Blank when it is the email or file itself."},
		"href":             schema{"type": "string", "description": "That document's address, when it has one."},
		"first_page":       schema{"type": "integer", "description": "When that document is a PDF read in runs of pages, the first of its pages the extract was read from."},
		"last_page":        schema{"type": "integer", "description": "When that document is a PDF read in runs of pages, the last of its pages the extract was read from."},
		"terminal":         schema{"type": "string", "description": "The email, shared file, year calendar or wiki page it belongs to."},
		"name":             schema{"type": "string", "description": "That email's or file's name."},
		"summary":          schema{"type": "string", "description": "The extract's summary."},
		"superseded_by":    schema{"type": "string", "description": "The readable document that replaces this extract or a document above it in full; absent when none is readable."},
		"replacement_href": schema{"type": "string", "description": "The replacement document's href, when it has one."},
		"score":            schema{"type": "number", "description": "What it ranked by: 1 when its email's or file's name holds every word; else its closest chunk's cosine similarity to the words, at least the floor."},
	}}
	schemas["SearchHit"] = schema{"type": "object", "required": []string{"id", "name", "summary"}, "properties": schema{
		"id":      schema{"type": "string", "description": "The group or person."},
		"name":    schema{"type": "string"},
		"href":    schema{"type": "string", "description": "The page it has on the Helios apps, when it has one."},
		"summary": schema{"type": "string"},
		"score":   schema{"type": "number", "description": "What it ranked by: 1 when its name holds every word; else its closest chunk's cosine similarity to the words, at least the floor."},
	}}
	schemas["SearchBundle"] = schema{"type": "object", "required": []string{"refs"}, "properties": schema{
		"refs": schema{"type": "array", "items": schema{"$ref": "#/components/schemas/SearchRef"}, "description": "At most five matching extracts that belong together, best first: an email's or file's own, one per source however many extracts it was read in, and near-identical copies from emails or files that started no result of their own."},
	}}
	schemas["Sent"] = schema{"type": "object", "required": []string{"result", "sent"}, "properties": schema{
		"result": schema{"type": "array", "items": schema{"type": "string"}, "description": "The invitation MESSAGE written, for invite; empty otherwise."},
		"sent":   schema{"type": "integer", "description": "How many people mail was queued for."},
	}}
	schemas["Draft"] = schema{"type": "object", "properties": schema{
		"list":      schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "The email list the draft edits, when it is saved already; the caller must run it."},
		"name":      schema{"type": "string", "description": "The draft's name, for describe-group."},
		"ruleWords": schema{"type": "array", "items": schema{"type": "string"}, "description": "Each rule in words, for describe-group."},
		"rules": schema{"type": "array", "description": "RULE rows without a group, in order.", "items": schema{"type": "object", "properties": schema{
			"exclude": schema{"type": "boolean"}, "target": schema{"type": "string"}, "person": schema{"type": "string"},
			"search": schema{"type": "string"}, "replace_with": schema{"type": "string"}, "within": schema{"type": "string"},
		}}},
		"members": schema{"type": "array", "description": "People put on the draft or kept off it by hand.", "items": schema{"type": "object", "required": []string{"person"}, "properties": schema{
			"person":  schema{"type": "string", "pattern": idPattern(PersonPrefix)},
			"member":  schema{"type": "string", "enum": []string{"", "yes", "excluded", "cancelled"}, "description": "Their membership. Blank, yes, excluded or cancelled."},
			"invited": schema{"type": "string", "enum": []string{"", "yes", "excluded"}, "description": "On an activity, their guest-list override. Blank, yes or excluded."},
		}}},
	}}
	described := func(about string) schema {
		return object("Claude's description of "+about+".", []string{"description"}, schema{"description": schema{"type": "string"}})
	}
	claudeFailures := func(out schema) schema {
		out["429"] = failure("Too many Claude calls from this person this hour.")
		out["502"] = failure("Claude could not answer right now.")
		return refusals(out)
	}
	crop := schema{"type": "integer", "minimum": 0}
	paths := schema{
		"/api/q": schema{
			"query": schema{
				"tags":        []string{"read"},
				"summary":     "Run a query as the signed-in person",
				"operationId": "query",
				"requestBody": schema{"required": true, "content": schema{
					"text/plain":       schema{"schema": schema{"type": "string"}, "examples": examples},
					"application/json": schema{"schema": schema{"oneOf": []schema{component("Query"), component("Queries")}}},
				}},
				"responses": refusals(schema{
					"200": schema{"description": "The IDs the query answers and every row it reached; for several named queries, each one's IDs by name and every row once.", "content": schema{"application/json": schema{"schema": schema{"oneOf": []schema{component("Answer"), component("Answers")}}}}},
					"400": failure("The query does not parse or check against the schema."),
				}),
			},
			"post": schema{
				"tags":        []string{"write"},
				"summary":     fmt.Sprintf("Apply a batch of writes, all or none, at most %d from anyone but a super admin", batchEdits),
				"operationId": "write",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": component("Batch")}}},
				"responses": refusals(schema{
					"200": answers("The ID each write touched.", "Written"),
					"400": failure("A write that does not check, naming it."),
				}),
			},
		},
		"/api/do/photo": schema{
			"post": schema{
				"tags":    []string{"do"},
				"summary": "Add a photo of a person, a group or a wiki page, or an event's highlight",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type": "object",
					"properties": schema{
						"person": schema{"type": "string", "pattern": idPattern(PersonPrefix)}, "group": schema{"type": "string", "pattern": idPattern(GroupPrefix)},
						"document":  schema{"type": "string", "pattern": idPattern(DocumentPrefix)},
						"highlight": schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "The event it is a highlight of, added after its other highlights."},
						"photo":     schema{"type": "string", "contentMediaType": "application/octet-stream"},
						"stock":     schema{"type": "string", "pattern": idPattern(StockPrefix), "description": "A stock picture someone imported, in place of photo."},
						"crop_left": crop, "crop_top": crop, "crop_width": crop, "crop_height": crop,
					},
				}}}},
				"responses": refusals(schema{"200": answers("The new PHOTO and the original's hash.", "Stored"), "400": failure("Not an image, no picture imported for the stock ID, a bad crop box, or not exactly one of person, group, document and highlight.")}),
			},
		},
		"/api/album-cover/{id}": schema{
			"get": schema{
				"tags":        []string{"do"},
				"summary":     "Read the cover of a shared Google Photos album",
				"description": "The picture the album's own page names for link previews, read from Google Photos and kept in memory for a while.",
				"parameters":  []schema{{"name": "id", "in": "path", "required": true, "description": "The album's GROUP ID.", "schema": schema{"type": "string"}}},
				"responses": schema{
					"200": schema{"description": "The cover.", "content": schema{"image/*": schema{}}},
					"403": failure("The caller is in no person's row."),
					"404": failure("No album the caller may read, or its link opens no shared Google Photos album."),
				},
			},
		},
		"/api/do/flyer": schema{
			"post": schema{
				"tags":    []string{"do"},
				"summary": "Set a group's flyer",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"group"},
					"properties": schema{
						"group": schema{"type": "string", "pattern": idPattern(GroupPrefix)},
						"flyer": schema{"type": "string", "contentMediaType": "application/octet-stream", "description": "Kept as sent in flyer_original; the server then makes flyer, a JPEG with every tag dropped, from it."},
						"stock": schema{"type": "string", "pattern": idPattern(StockPrefix), "description": "A stock picture someone imported, in place of flyer."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The GROUP and the flyer's hash.", "Stored"), "400": failure("Not an image, or no picture imported for the stock ID.")}),
			},
		},
		"/api/do/share-picture": schema{
			"post": schema{
				"tags":    []string{"do"},
				"summary": "Set a celebration's or party's own link preview picture",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"group"},
					"properties": schema{
						"group":   schema{"type": "string", "pattern": idPattern(GroupPrefix)},
						"picture": schema{"type": "string", "contentMediaType": "application/octet-stream", "description": "Kept as sent in share_picture_original; the server then makes share_picture, a JPEG with every tag dropped, from it."},
						"stock":   schema{"type": "string", "pattern": idPattern(StockPrefix), "description": "A stock picture someone imported, in place of picture."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The GROUP and the picture's hash.", "Stored"), "400": failure("Not an image, or no picture imported for the stock ID.")}),
			},
		},
		"/api/do/design-picture": schema{
			"post": schema{
				"tags":    []string{"do"},
				"summary": "Set the picture that fills an event's Gather card or the page behind it",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"group", "part"},
					"properties": schema{
						"group":   schema{"type": "string", "pattern": idPattern(GroupPrefix)},
						"part":    schema{"type": "string", "enum": []string{"card", "backdrop"}, "description": "Which picture: card sets card_picture_original, backdrop sets backdrop_picture_original."},
						"picture": schema{"type": "string", "contentMediaType": "application/octet-stream", "description": "Kept as sent in the _original column; the server then makes card_picture or backdrop_picture from it, a JPEG with every tag dropped, or for an animated GIF the GIF kept moving, as uploaded when its long side is already at most 1280 pixels and redrawn down to that when larger."},
						"stock":   schema{"type": "string", "pattern": idPattern(StockPrefix), "description": "A stock picture someone imported, in place of picture."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The GROUP and the picture's hash.", "Stored"), "400": failure("Not an image, no picture imported for the stock ID, or a part other than card or backdrop.")}),
			},
		},
		"/api/do/page-picture": schema{
			"post": schema{
				"tags":    []string{"do"},
				"summary": "Set the picture that fills the background of one of an event's Gather invitation pages",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"page"},
					"properties": schema{
						"page":    schema{"type": "string", "pattern": idPattern(InvitePagePrefix)},
						"picture": schema{"type": "string", "contentMediaType": "application/octet-stream", "description": "Kept as sent in picture_original; the server then makes picture, a JPEG with every tag dropped, from it."},
						"stock":   schema{"type": "string", "pattern": idPattern(StockPrefix), "description": "A stock picture someone imported, in place of picture."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The INVITE_PAGE and the picture's hash.", "Stored"), "400": failure("Not an image, or no picture imported for the stock ID.")}),
			},
		},
		"/api/do/theme": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Upload a Gather theme: its theme file and the pictures it names, loose or zipped",
				"description": "The theme is the caller's own, which only their invitations use. Uploading the caller's theme with the same key again replaces it, its pictures included. The server unpacks any zip, takes the one theme.json (or, with none of that name, the one .json file) as the theme, and keeps the pictures the design names by file name; every other file is left out. When exactly one picture the design names is missing and exactly one dropped picture is unnamed, that picture is taken under the missing name. The format and its rules are in the theme kit, GET /open/theme-kit.md on Gather.",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"file"},
					"properties": schema{
						"file": schema{"type": "array", "items": schema{"type": "string", "contentMediaType": "application/octet-stream"}, "description": "The theme's files, each with its file name: theme.json, its pictures, or zips holding them."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The THEME, then each row the upload wrote.", "Stored"), "400": failure("No theme file or more than one, the theme breaks the standard, or a picture it names is missing or not an image.")}),
			},
		},
		"/api/do/theme-design": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Save a Gather theme's design from the theme editor, in place or as the caller's own copy",
				"description": "The design is the theme's JSON with only what differs from the standard (GET /open/theme-standard), naming pictures by file name. In place, it replaces the theme's name, blurb and design, takes the pictures sent and drops those the design no longer names; only Gather's admins may. As a copy, it makes a new theme of the caller's own under the same key, or that key with -copy after it, keeping the pictures the design still names.",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"theme", "name", "design"},
					"properties": schema{
						"theme":  schema{"type": "string", "description": "The THEME the editor opened."},
						"name":   schema{"type": "string"},
						"blurb":  schema{"type": "string"},
						"design": schema{"type": "string", "description": "The design as JSON."},
						"copy":   schema{"type": "string", "enum": []string{"yes"}, "description": "yes to save a copy of the caller's own and leave the theme as it is."},
						"event":  schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "With copy, the event whose theme becomes the copy in the same write, with its envelope, seal and liner where they named the theme copied."},
						"file":   schema{"type": "array", "items": schema{"type": "string", "contentMediaType": "image/*"}, "description": "New pictures, each sent under the file name the design names it by."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The THEME saved: the theme itself, or the copy.", "Stored"), "400": failure("The design breaks the standard, or names a picture neither the theme nor the request has.")}),
			},
		},
		"/api/do/pronunciation": schema{
			"post": schema{
				"tags":    []string{"do"},
				"summary": "Record how a person's or a family's name is said",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"recording"},
					"properties": schema{
						"person": schema{"type": "string", "pattern": idPattern(PersonPrefix)}, "group": schema{"type": "string", "pattern": idPattern(GroupPrefix)},
						"recording": schema{"type": "string", "contentMediaType": "audio/*", "description": "Typed by its part's Content-Type: WebM, MP4, MP3, Ogg or WAV audio. Kept as sent in pronunciation_original; the server then makes pronunciation, an AAC M4A, from it."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The PERSON or GROUP and the recording's hash.", "Stored"), "400": failure("Not a supported recording, or neither or both of person and group.")}),
			},
		},
		"/api/do/file": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Add a file the community received or shared",
				"description": "The file's type is its part's Content-Type, or read from its bytes when that is absent or application/octet-stream. Mail (message/rfc822) is read from its headers alone and takes no other field; anything else needs url and becomes a root of kind file, or calendar with kind=calendar. published is optional when the publication date is unknown. Repeated sent_to fields name audience groups, attached atomically with the file. supersedes names the previous root of the same kind; its superseded_by is set to the imported document atomically. An unchanged upload reuses the existing document and never replaces itself.",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"file"},
					"properties": schema{
						"file":       schema{"type": "string", "contentMediaType": "application/octet-stream"},
						"kind":       schema{"type": "string", "enum": []string{"calendar"}},
						"name":       schema{"type": "string"},
						"url":        schema{"type": "string", "format": "uri"},
						"published":  schema{"type": "string", "description": "When the file last changed, if known, in school time, as " + cells.StampFormat},
						"sent_to":    schema{"type": "array", "items": schema{"type": "string", "pattern": idPattern(GroupPrefix)}, "description": "Audience groups whose members and managers may read the file."},
						"supersedes": schema{"type": "string", "pattern": idPattern(DocumentPrefix), "description": "The previous document this file replaces in full. Requires permission to set that document's superseded_by."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The root DOCUMENT holding the file and its hash.", "Stored"), "400": failure("Mail that does not parse or has no readable Date, or another file with no url or an invalid published moment.")}),
			},
		},
		"/api/do/fetched": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Fill a linked document still to fetch",
				"description": "Takes the body a fetch got for a linked document whose content is blank, which becomes the document's content if it is kept, or sets fetch to refused if not.",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"document", "body"},
					"properties": schema{
						"document": schema{"type": "string", "pattern": idPattern(DocumentPrefix)},
						"body":     schema{"type": "string", "contentMediaType": "application/octet-stream"},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The DOCUMENT, and the content's hash, or the fetch it was set to and why.", "Fetched"), "400": failure("Not a linked document still to fetch, or no body.")}),
			},
		},
		"/api/do/thumbnail": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Set a document's thumbnail",
				"description": "Takes a picture of a document whose thumbnailed is blank, such as a PDF's first page drawn on a laptop, scales it to the server's thumbnail and sets the document's thumbnail and thumbnailed.",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"document", "content", "picture"},
					"properties": schema{
						"document": schema{"type": "string", "pattern": idPattern(DocumentPrefix)},
						"content":  schema{"type": "string", "pattern": idPattern(ContentPrefix), "description": "The CONTENT the picture was drawn from, which must still be the document's."},
						"picture":  schema{"type": "string", "contentMediaType": "image/png"},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The DOCUMENT and the thumbnail's hash.", "Stored"), "400": failure("Not a document still to thumbnail, or no picture that decodes.")}),
			},
		},
		"/api/do/pdf-page": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Store a client-rendered PDF page",
				"description": "Import mode only. Stores one PNG page as a child document of the unchanged PDF. Pages upload in order; identical retries are idempotent. Sets rendered when all declared pages are present. Rendering runs on the client.",
				"requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{
					"type":     "object",
					"required": []string{"document", "content", "page", "pages", "picture"},
					"properties": schema{
						"document": schema{"type": "string", "pattern": idPattern(DocumentPrefix)},
						"content":  schema{"type": "string", "pattern": idPattern(ContentPrefix), "description": "The CONTENT the picture was drawn from, which must still be the document's."},
						"page":     schema{"type": "integer", "minimum": 1, "description": "The one-based page number."},
						"pages":    schema{"type": "integer", "minimum": 1, "description": "The total number of pages in the PDF."},
						"picture":  schema{"type": "string", "contentMediaType": "image/png"},
					},
				}}}},
				"responses": refusals(schema{"200": answers("The parent DOCUMENT and the page image's hash.", "Stored"), "400": failure("A stale source PDF, inconsistent page numbers, or an invalid PNG.")}),
			},
		},
		"/api/do/change-ticket": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Switch or drop an unpaid ticket",
				"description": "Switches someone's ticket that is still unpaid and not invoiced to another of the event's tickets, or drops it: its payment is cancelled and any open checkout naming it expired. Only the household paying for it may. Switching needs tickets on sale; a paid or free ticket is refused, as is one whose payment has gone through or is processing.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":     "object",
					"required": []string{"event", "person"},
					"properties": schema{
						"event":  schema{"type": "string", "pattern": idPattern(GroupPrefix)},
						"person": schema{"type": "string", "pattern": idPattern(PersonPrefix), "description": "Who holds the unpaid ticket."},
						"type":   schema{"type": "string", "description": "The ticket to switch to; blank drops it."},
						"amount": schema{"type": "string", "description": "What to pay, in dollars, where the ticket's pricing is suggested."},
					},
				}}}},
				"responses": refusals(schema{"200": answers("Changed.", "Empty"), "400": failure("A ticket the event doesn't sell, not for their age, or sold out."), "409": failure("No unpaid ticket there, or its payment is going through.")}),
			},
		},
		"/api/do/sold-out-tickets": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Which of an event's tickets are sold out",
				"description": "Lists the event's tickets with a limit whose places are all taken by paid or free tickets.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type": "object", "required": []string{"event"}, "properties": schema{"event": schema{"type": "string", "pattern": idPattern(GroupPrefix)}},
				}}}},
				"responses": refusals(schema{"200": answers("The sold-out tickets, in soldOut.", "Places")}),
			},
		},
		"/api/do/answer": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Say who is coming",
				"description": "Records one person's answer to an event, party or activity the caller can see, in place of whatever they answered before: yes, no, maybe where it is offered, or blank for no answer. The caller answers for themselves, their household and their guests, and those who run the group for anyone. hidden, for the caller alone, hides it from them and clears their answer, unless the event has passed, when the answer stays; any other answer shows it again. The caller's own answer makes the Going, Not Going and Maybe groups if they are missing; an answer for someone else is refused until the group it lands in exists, as it does on every event and once invitations go out on a party or activity.",
				"requestBody": jsonBody([]string{"group", "person", "answer"}, schema{
					"group":  schema{"type": "string", "pattern": idPattern(GroupPrefix)},
					"person": schema{"type": "string", "pattern": idPattern(PersonPrefix)},
					"answer": schema{"type": "string", "enum": []string{"yes", "no", "maybe", "hidden", ""}},
				}),
				"responses": refusals(schema{"200": answers("Recorded.", "Empty"), "404": failure("No event, party or activity the caller can see.")}),
			},
		},
		"/api/do/add-rsvp-guest": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Add a guest to an RSVP while ticket sales are closed",
				"description": "On an open event that sells tickets, has its sales closed and hasn't passed, adds a new guest the caller brings, answered yes, with no ticket and no payment. The caller can't be a student, someone in their household must be on the guest list or coming, and the event must sell a ticket the guest's age could take later. A name the caller already brought is refused, as are more than 20 guests.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":     "object",
					"required": []string{"event", "name"},
					"properties": schema{
						"event": schema{"type": "string"},
						"name":  schema{"type": "string"},
						"child": schema{"type": "boolean"},
						"answers": schema{"type": "array", "items": schema{"type": "object", "required": []string{"question", "value"}, "properties": schema{
							"question": schema{"type": "string"},
							"value":    schema{"type": "string"},
						}}},
					},
				}}}},
				"responses": refusals(schema{"200": answers("Added.", "Empty")}),
			},
		},
		"/api/do/buy-tickets": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Buy an event's tickets and items",
				"description": "Takes the event's tickets for people in the caller's household or guests the caller brought, of each ticket's ages, or for guests named here (a guest marked child takes no adults' ticket), at most one each and while there is room (a ticket not yet paid for takes no place), and its items, paying a ticket's or item's price or, where its pricing is suggested, the amount given (nothing, or at least $0.50). Writes a membership of the ticket for each, and a payment the caller owes for each one that costs something, all at once, and mails the caller what they have; answers a pay link for those payments.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":     "object",
					"required": []string{"event"},
					"properties": schema{
						"event": schema{"type": "string", "pattern": idPattern(GroupPrefix)},
						"tickets": schema{"type": "array", "items": schema{"type": "object", "required": []string{"type"}, "properties": schema{
							"type":   schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "The ticket, a GROUP of kind ticket under the event."},
							"person": schema{"type": "string", "pattern": idPattern(PersonPrefix), "description": "Who holds it, in the caller's household or a guest the caller brought."},
							"name":   schema{"type": "string", "description": "A guest's name, in place of person."},
							"child":  schema{"type": "boolean", "description": "The named guest is a child."},
							"answers": schema{"type": "array", "description": "The named guest's answers to the event's questions for them.", "items": schema{"type": "object", "required": []string{"question", "value"}, "properties": schema{
								"question": schema{"type": "string", "pattern": idPattern(QuestionPrefix)},
								"value":    schema{"type": "string"},
							}}},
							"amount": schema{"type": "string", "description": "What to pay, in dollars, where the ticket's pricing is suggested."},
						}}},
						"items": schema{"type": "array", "items": schema{"type": "object", "required": []string{"item"}, "properties": schema{
							"item":     schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "The item, a GROUP of kind item under the event."},
							"quantity": schema{"type": "integer", "minimum": 0, "description": "How many, for an item at a set price; with what the caller already bought, at most its per_person."},
							"amount":   schema{"type": "string", "description": "What to pay, in dollars, where the item's pricing is suggested."},
						}}},
						"owed": schema{"type": "array", "description": "Unpaid payments of the caller's household to pay in the same checkout; any that aren't theirs or aren't owed are left out.", "items": schema{"type": "string", "pattern": idPattern(PaymentPrefix)}},
					},
				}}}},
				"responses": refusals(schema{
					"200": schema{"description": "How many tickets, and the pay link when anything is owed, covering this order's payments and the owed ones named.", "content": schema{"application/json": schema{"schema": schema{
						"type":       "object",
						"properties": schema{"tickets": schema{"type": "integer"}, "pay": schema{"type": "string"}},
					}}}},
					"400": failure("A ticket someone may not hold, one already held, none left, or an amount Stripe can't take."),
				}),
			},
		},
		"/api/do/checkout": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Start paying for tickets",
				"description": "Answers a pay link for the named payments that are still owed and billed to the caller or someone in their household; opening the link sends the browser on to a Stripe Checkout for them, and Stripe's word that they are paid marks them paid.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":       "object",
					"required":   []string{"payments"},
					"properties": schema{"payments": schema{"type": "array", "items": schema{"type": "string", "pattern": idPattern(PaymentPrefix)}}},
				}}}},
				"responses": refusals(schema{
					"200": schema{"description": "The pay link, a path on the same host.", "content": schema{"application/json": schema{"schema": schema{
						"type":       "object",
						"properties": schema{"pay": schema{"type": "string"}},
					}}}},
					"400": failure("None of the payments is owed and the caller's to pay."),
				}),
			},
		},
		"/api/do/highlights-sign-in": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Start choosing an event's highlights in Google Photos",
				"description": "For whoever may add the event's highlights, answers the Google sign-in address that asks to see the photos they pick, which sends the browser back to Gather's /photos/connected with a token and the event as its state.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{"type": "object", "required": []string{"group"}, "properties": schema{"group": schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "The event."}}}}}},
				"responses": refusals(schema{"200": schema{"description": "The sign-in address.", "content": schema{"application/json": schema{"schema": schema{
					"type":       "object",
					"properties": schema{"url": schema{"type": "string"}},
				}}}}}),
			},
		},
		"/api/do/highlights-pick": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Open Google Photos' picker for an event's highlights",
				"description": "Opens a Google Photos picker session with the token the sign-in gave and answers its address. Once the photos are picked, the server copies each, at most 2048 pixels on its long side, into a PHOTO naming the event in highlight, after its other highlights, leaving out one it already has; videos are skipped.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":     "object",
					"required": []string{"group", "token"},
					"properties": schema{
						"group": schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "The event."},
						"token": schema{"type": "string", "description": "The access token Google's sign-in sent back, held in memory only while the picks are copied."},
					},
				}}}},
				"responses": refusals(schema{"200": schema{"description": "The picker's address.", "content": schema{"application/json": schema{"schema": schema{
					"type":       "object",
					"properties": schema{"picker": schema{"type": "string"}},
				}}}}}),
			},
		},
		"/api/do/highlights-status": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "How the caller's latest pick of an event's highlights stands",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{"type": "object", "required": []string{"group"}, "properties": schema{"group": schema{"type": "string", "pattern": idPattern(GroupPrefix), "description": "The event."}}}}}},
				"responses": refusals(schema{"200": schema{"description": "Its state - blank for none, picking, copying, done, expired or failed - how many photos were picked and how many are copied so far, and what failed.", "content": schema{"application/json": schema{"schema": schema{
					"type": "object",
					"properties": schema{
						"state":  schema{"type": "string", "enum": []string{"", "picking", "copying", "done", "expired", "failed"}},
						"picked": schema{"type": "integer"},
						"copied": schema{"type": "integer"},
						"error":  schema{"type": "string"},
					},
				}}}}}),
			},
		},
		"/api/do/person-at": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Find who holds an address",
				"description": "Answers the person whose address it is, someone in the directory before a guest, whether or not the caller may read them, so a guest named by address is used rather than made again; blank when nobody holds it.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":       "object",
					"required":   []string{"address"},
					"properties": schema{"address": schema{"type": "string", "format": "email"}},
				}}}},
				"responses": refusals(schema{
					"200": schema{"description": "The person, or blank.", "content": schema{"application/json": schema{"schema": schema{
						"type":       "object",
						"properties": schema{"person": schema{"type": "string"}},
					}}}},
				}),
			},
		},
		"/api/do/search": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Search groups, people and documents",
				"description": "Answers, for each of GROUP, PERSON and DOCUMENT, the rows the caller may read best first: first the rows whose name holds every word, then the rows an embedded chunk of which lies close enough in meaning to the words. A document result is a bundle of refs, best first: a hit joins the result its own email or file started, else the result holding a near-identical copy of it, else starts one. Documents with a readable replacement rank after current documents; within each, equal scores come newest first.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":     "object",
					"required": []string{"words"},
					"properties": schema{
						"words": schema{"type": "string"},
						"limits": schema{
							"type":                 "object",
							"description":          "How many results to answer for each table, 0 to leave a table out; a table not named gets 10.",
							"properties":           schema{"GROUP": schema{"type": "integer", "minimum": 0}, "PERSON": schema{"type": "integer", "minimum": 0}, "DOCUMENT": schema{"type": "integer", "minimum": 0}},
							"additionalProperties": false,
						},
					},
				}}}},
				"responses": refusals(schema{
					"200": schema{"description": "The hits by table.", "content": schema{"application/json": schema{"schema": schema{
						"type": "object",
						"properties": schema{
							"GROUP":    schema{"type": "array", "items": component("SearchHit")},
							"PERSON":   schema{"type": "array", "items": component("SearchHit")},
							"DOCUMENT": schema{"type": "array", "items": component("SearchBundle")},
						},
					}}}},
					"400": failure("No words, or a limit naming a table search does not answer, or under 0."),
				}),
			},
		},
		"/api/do/compose": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Write a query from a description",
				"description": "For anyone in the directory, counted against their hourly Claude allowance. Asks Claude for a query in the language answering the words, and answers what it understood them to ask for and the query, blank when it found none. Nothing is run.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{
					"type":       "object",
					"required":   []string{"words"},
					"properties": schema{"words": schema{"type": "string"}},
				}}}},
				"responses": refusals(schema{
					"200": schema{"description": "What Claude understood, and the query.", "content": schema{"application/json": schema{"schema": schema{
						"type":       "object",
						"required":   []string{"understanding", "query"},
						"properties": schema{"understanding": schema{"type": "string"}, "query": schema{"type": "string"}},
					}}}},
					"400": failure("No words, or Claude refused or could not answer."),
					"429": failure("Too many Claude calls from this person this hour."),
				}),
			},
		},
		"/api/do/subscription": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Subscribe the caller to an email list's mail, or unsubscribe them",
				"description": "For someone in the group or already unsubscribed from it. Unsubscribing puts the caller in the list's unsubscribed group, made at the first unsubscribe; subscribing takes them out. They stay a member either way. Written as the mailer.",
				"requestBody": jsonBody([]string{"group"}, schema{
					"group":      schema{"type": "string", "pattern": idPattern(GroupPrefix)},
					"subscribed": schema{"type": "boolean", "description": "true to get the list's mail again, false or absent to stop it."},
				}),
				"responses": refusals(schema{
					"200": answers("The group.", "Written"),
					"400": failure("A body that is not JSON."),
					"404": failure("No open group the caller is in or unsubscribed from."),
				}),
			},
		},
		"/api/do/wiki": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Save a wiki page and its side cards",
				"description": "Stores each body as markdown content and writes the page's DOCUMENT, a new one when document is blank, with its side cards as child DOCUMENTs in the order sent. When sides is sent, it is the whole set: a side card with no id is new and one left out is removed; without it, the side cards stay as they are.",
				"requestBody": jsonBody([]string{"name"}, schema{
					"document": schema{"type": "string", "pattern": "^$|" + idPattern(DocumentPrefix), "description": "The page to save over, blank for a new page."},
					"parent":   schema{"type": "string", "pattern": "^$|" + idPattern(DocumentPrefix), "description": "The page it sits under, blank for the top."},
					"slug":     schema{"type": "string"},
					"name":     schema{"type": "string"},
					"body":     schema{"type": "string", "description": "Markdown, at most " + strconv.Itoa(wikiLimit) + " bytes."},
					"sides": schema{"type": "array", "items": schema{"type": "object", "required": []string{"name"}, "properties": schema{
						"id":   schema{"type": "string", "pattern": "^$|" + idPattern(DocumentPrefix)},
						"name": schema{"type": "string"},
						"body": schema{"type": "string"},
					}}},
				}),
				"responses": refusals(schema{
					"200": answers("The page's DOCUMENT and its body's hash.", "Stored"),
					"400": failure("No title, a body too long, a bad slug or parent, or a body that is not JSON."),
				}),
			},
		},
		"/api/do/draft-members": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Work out whom an unsaved email list would hold",
				"description": "Answers the draft's effective members, each with why, and how many people each rule picks out, apart from those kept off. Writes nothing. Refused unless the caller may see the members of every group a rule names and every person named, and runs list when one is given.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": component("Draft")}}},
				"responses": refusals(schema{
					"200": object("Who the draft holds.", []string{"members", "ruleCounts", "ruleKeptOff"}, schema{
						"members": schema{"type": "array", "items": schema{"type": "object", "required": []string{"person", "reasons"}, "properties": schema{
							"person": schema{"type": "string"},
							"name":   schema{"type": "string", "description": "Their name, when the caller may see them."},
							"reasons": schema{"type": "array", "items": schema{"type": "object", "properties": schema{
								"rule":    schema{"type": "integer", "description": "An index into the rules sent."},
								"added":   schema{"type": "boolean"},
								"invited": schema{"type": "boolean", "description": "On the draft as an activity guest, invited=yes."},
							}}},
						}}},
						"ruleCounts":  schema{"type": "array", "items": schema{"type": "integer"}, "description": "How many people each rule picks out and puts on the list, in the rules' order: those its membership rows keep off are left out."},
						"ruleKeptOff": schema{"type": "array", "items": schema{"type": "integer"}, "description": "How many people each rule picks out whom their membership rows keep off the list, in the rules' order."},
					}),
					"400": failure("A membership other than blank, yes, excluded or cancelled, an activity invitation other than blank, yes or excluded, or a body that is not JSON."),
				}),
			},
		},
		"/api/do/describe-group": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Have Claude describe an unsaved email list",
				"description": "Takes the same draft as draft-members, with its name and its rules in words, checked the same way, and answers a description Claude writes from them and from a tally of who the draft holds by role, grade and classroom.",
				"requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": component("Draft")}}},
				"responses":   claudeFailures(schema{"200": described("the list"), "400": failure("A description too long, or a body that is not JSON.")}),
			},
		},
		"/api/do/describe-activity": schema{
			"post": schema{
				"tags":    []string{"do"},
				"summary": "Have Claude describe a volunteer activity being written",
				"requestBody": jsonBody([]string{}, schema{
					"title": schema{"type": "string"}, "parent": schema{"type": "string"}, "category": schema{"type": "string"},
					"when": schema{"type": "string"}, "notes": schema{"type": "string"},
				}),
				"responses": claudeFailures(schema{"200": described("the activity"), "400": failure("A description too long, or a body that is not JSON.")}),
			},
		},
		"/api/do/describe-event": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Have Claude write an invitation's summary or a party's description",
				"description": "Rewrites the hosts' notes, or writes from the details alone, into a few sentences to the guests in the mood of the design's kicker line; with kind party, into a fundraiser party's description on Helios Celebrate, in Markdown, keeping its chip and callout lines; with kind celebration_page, into a page of a Celebrate celebration titled heading, in Markdown, keeping its headings, button lines and callouts.",
				"requestBody": jsonBody([]string{}, schema{
					"kind": schema{"type": "string", "enum": []string{"", "party", "celebration_page"}}, "heading": schema{"type": "string"},
					"title": schema{"type": "string"}, "subtitle": schema{"type": "string"}, "when": schema{"type": "string"},
					"where": schema{"type": "string"}, "hosts": schema{"type": "string"}, "kicker": schema{"type": "string"}, "notes": schema{"type": "string"},
				}),
				"responses": claudeFailures(schema{"200": described("the invitation"), "400": failure("A summary too long, or a body that is not JSON.")}),
			},
		},
		"/api/do/describe-guest-words": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Have Claude write an invitation's page or a message to its guests",
				"description": "For the hosts (runs_list). Rewrites the hosts' notes, or writes from the invitation alone, as one of its extra pages (page, Markdown, under heading, the page's title) or the words of an email to its guests (mail, plain text, heading being its subject or kind), in the mood of the design's kicker line. The title, date, place, hosts and kicker come from the invitation itself.",
				"requestBody": jsonBody([]string{"group", "kind"}, schema{
					"group": schema{"type": "string", "pattern": idPattern(GroupPrefix)}, "kind": schema{"type": "string", "enum": []string{"page", "mail"}},
					"heading": schema{"type": "string"}, "notes": schema{"type": "string"},
				}),
				"responses": claudeFailures(schema{"200": described("the page or message"), "400": failure("A kind other than page or mail, words too long, or a body that is not JSON."), "404": failure("No event, party or activity the caller can see.")}),
			},
		},
		"/api/do/describe-charity": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Have Claude look a charity up",
				"description": "For the Birthdays team alone (birthday_team). Answers a sentence on the charity and its donation link.",
				"requestBody": jsonBody([]string{"name"}, schema{"name": schema{"type": "string"}, "url": schema{"type": "string", "description": "The charity's site, when known."}}),
				"responses": claudeFailures(schema{
					"200": object("The charity's sentence and donation link.", []string{"description", "url"}, schema{"description": schema{"type": "string"}, "url": schema{"type": "string"}}),
					"400": failure("No name, or a body that is not JSON."),
					"404": failure("Claude found no such charity."),
				}),
			},
		},
		"/api/do/invite": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Send a guest list's invitation to people waiting for it",
				"description": "For an event, party or activity the caller can see. The hosts (runs_list) send it to anyone waiting, or to everyone waiting when people is empty, and may mark it sent without mailing it (skip); anyone else sends it only to people they brought. With again, the hosts send it once more to people named who were sent it and are still on the list, as a reminder.",
				"requestBody": jsonBody([]string{"group"}, schema{
					"group":  schema{"type": "string", "pattern": idPattern(GroupPrefix)},
					"people": schema{"type": "array", "items": schema{"type": "string", "pattern": idPattern(PersonPrefix)}},
					"skip":   schema{"type": "boolean"},
					"again":  schema{"type": "boolean"},
				}),
				"responses": refusals(schema{
					"200": answers("The invitation MESSAGE and how many it went to.", "Sent"),
					"400": failure("Someone not waiting for the invitation, or, with again, someone not sent it yet or without an address, or a body that is not JSON."),
					"404": failure("No event, party or activity the caller can see."),
				}),
			},
		},
		"/api/do/guest-mail": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Mail a guest list",
				"description": "For the hosts (runs_list). reminder, message and thanks go to people who hold an invitation or skip copy, a queued copy included, whose answer is in to (yes, maybe, no, or none for no answer) or who are named in people, skipping anyone since kept off; thanks only once the open event has begun, and it is sent even after the event has passed; update goes to everyone with such a copy but those who said no and those kept off; cancel sets the group's status to cancelled and, with notify, mails everyone with such a copy, kept off included. A copy that failed before it was sent does not count.",
				"requestBody": jsonBody([]string{"group", "kind"}, schema{
					"group":   schema{"type": "string", "pattern": idPattern(GroupPrefix)},
					"kind":    schema{"type": "string", "enum": []string{"reminder", "message", "update", "cancel", "thanks"}},
					"to":      schema{"type": "array", "items": schema{"type": "string", "enum": []string{"yes", "maybe", "no", "none"}}},
					"people":  schema{"type": "array", "items": schema{"type": "string", "pattern": idPattern(PersonPrefix)}},
					"subject": schema{"type": "string"},
					"text":    schema{"type": "string", "maxLength": maxGuestWords},
					"notify":  schema{"type": "boolean"},
				}),
				"responses": refusals(schema{
					"200": answers("How many it went to.", "Sent"),
					"400": failure("An unknown kind, words too long, a reminder or message with no subject or words, or a body that is not JSON."),
					"404": failure("No event, party or activity the caller can see."),
				}),
			},
		},
		"/api/do/remove-guest": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Take someone off a guest list",
				"description": "On an event or party, the hosts (runs_list) keep the person off (MEMBER.member excluded) and anyone else who may change that MEMBER row takes them off as cancelled; their answer goes with them. On an activity, the person's MEMBER.invited becomes excluded, and someone signed up cancels the sign-up instead. A host who adds them back with send mails them the invitation again; an activity guest brought back keeps the invitation they had.",
				"requestBody": jsonBody([]string{"group", "person"}, schema{
					"group":  schema{"type": "string", "pattern": idPattern(GroupPrefix)},
					"person": schema{"type": "string", "pattern": idPattern(PersonPrefix)},
				}),
				"responses": refusals(schema{
					"200": answers("The MEMBER row written.", "Sent"),
					"404": failure("No event, party or activity the caller can see."),
					"409": failure("An activity volunteer who signed up, who cancels the sign-up in HCA-Team."),
				}),
			},
		},
		"/api/do/change-guest-email": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Correct a guest's email address",
				"description": "For the hosts (runs_list) of a guest list the guest is on. Changes the address of a guest from outside the directory (PERSON source guest) in place, so the person, their answers and tickets stay the same and every list they are on reaches the new address. Nothing is mailed; an invitation already sent stays sent to the old address until it is sent again.",
				"requestBody": jsonBody([]string{"group", "person", "email"}, schema{
					"group":  schema{"type": "string", "pattern": idPattern(GroupPrefix)},
					"person": schema{"type": "string", "pattern": idPattern(PersonPrefix)},
					"email":  schema{"type": "string"},
				}),
				"responses": refusals(schema{
					"200": answers("The PERSON_EMAIL row written.", "Sent"),
					"400": failure("An address that is not one."),
					"403": failure("The caller does not host the list."),
					"404": failure("No such list, or the person is not a guest on it."),
					"409": failure("Someone else already has the address."),
				}),
			},
		},
		"/api/do/preview-invitation": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Preview an invitation as a guest from outside",
				"description": "For the hosts (runs_list). Answers the page a guest from outside sees, made out to a household no one is in: Piper and Wren McBird, with their kids Jay and Raven McBird when the event asks kids or adults a question of their own or has a kid on its list. Nothing is written; the page keeps the household's answers itself.",
				"requestBody": jsonBody([]string{"group"}, schema{"group": schema{"type": "string", "pattern": idPattern(GroupPrefix)}}),
				"responses": refusals(schema{
					"200": object("The guest's page.", []string{}, schema{}),
					"400": failure("A body that is not JSON."),
					"404": failure("No event, party or activity the caller can see."),
				}),
			},
		},
		"/api/do/add-guests": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Add people to a guest list",
				"description": "For the hosts (runs_list). Otherwise invites_guests: on an activity whose guests_invited_by is set, an effective member of that group or an invited outside guest; on an event or party whose join is others, anyone eligible (the eligible group blank, or an effective member of it). Each person is someone the caller can see, by ID, or someone from outside, by name and address: the person already holding the address, else a new guest. With family, two or more new guests become one family. Anyone added who has an address and no invitation yet is sent one, always for someone not a host and with send for a host.",
				"requestBody": jsonBody([]string{"group", "people"}, schema{
					"group": schema{"type": "string", "pattern": idPattern(GroupPrefix)},
					"people": schema{"type": "array", "items": schema{"type": "object", "properties": schema{
						"person": schema{"type": "string", "pattern": "^$|" + idPattern(PersonPrefix)},
						"name":   schema{"type": "string"},
						"email":  schema{"type": "string", "format": "email"},
					}}},
					"guest_of": schema{"type": "string", "pattern": "^$|" + idPattern(PersonPrefix), "description": "Who brings them: the caller or someone in their household, unless the caller is a host."},
					"family":   schema{"type": "boolean"},
					"answer":   schema{"type": "string", "enum": []string{"", "yes", "no", "maybe"}, "description": "The answer to give everyone added. Anyone may answer yes; the hosts may also answer no, or maybe where the event offers it."},
					"send":     schema{"type": "boolean"},
				}),
				"responses": refusals(schema{
					"200": answers("How many invitations were sent.", "Sent"),
					"400": failure("No one named, an address that is not one, an answer other than yes, or a body that is not JSON."),
					"404": failure("No event, party or activity the caller can see, or a person they can't."),
				}),
			},
		},
		"/api/do/report-draft": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "Draft a GitHub issue from a report",
				"description": "For super admins alone. Writes nothing.",
				"requestBody": jsonBody([]string{"report"}, schema{"report": schema{"type": "string", "pattern": idPattern(prefixOf("REPORT"))}}),
				"responses": refusals(schema{
					"200": object("The draft issue.", []string{"title", "body", "type", "labels", "repo"}, schema{
						"title": schema{"type": "string"}, "body": schema{"type": "string"}, "type": schema{"type": "string"},
						"labels": schema{"type": "array", "items": schema{"type": "string"}},
						"repo":   schema{"type": "string"},
					}),
					"400": failure("A body that is not JSON."),
					"404": failure("No such report."),
				}),
			},
		},
		"/api/do/file-report": schema{
			"post": schema{
				"tags":        []string{"do"},
				"summary":     "File a report as a GitHub issue",
				"description": "For super admins alone. Files the issue as given and marks the report filed.",
				"requestBody": jsonBody([]string{"report", "title", "type"}, schema{
					"report": schema{"type": "string", "pattern": idPattern(prefixOf("REPORT"))},
					"title":  schema{"type": "string"}, "body": schema{"type": "string"}, "type": schema{"type": "string"},
					"labels": schema{"type": "array", "items": schema{"type": "string"}},
				}),
				"responses": refusals(schema{
					"200": object("The issue filed.", []string{"issue"}, schema{"issue": schema{"type": "string"}}),
					"400": failure("No title or type, too long, an email address left in, or a body that is not JSON."),
					"404": failure("No such report."),
					"409": failure("The report is filed already."),
					"502": failure("GitHub would not take the issue."),
				}),
			},
		},
	}
	return schema{
		"openapi": "3.2.0",
		"info":    schema{"title": "Heliosian data model", "version": "1"},
		"tags": []schema{
			{"name": "read", "description": "The query language, as text or as JSON."},
			{"name": "write", "description": "Batches of inserts, sets and deletes."},
			{"name": "do", "description": "Calls that are more than writing rows."},
		},
		"security":   []schema{{}, {"token": []string{}}},
		"paths":      paths,
		"components": schema{"schemas": schemas, "securitySchemes": schema{"token": schema{"type": "http", "scheme": "bearer", "description": "An access token from the OAuth server the MCP host runs, to run as the person it names; Helios-Mode and Helios-Spoof as for a session."}}},
	}
}

func openapi(w http.ResponseWriter, r *http.Request) {
	serve.Write(w, r, http.StatusOK, spec())
}
