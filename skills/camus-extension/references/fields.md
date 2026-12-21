# Fields of a type or an element

A field is one mapping in a list of fields: `fields` of a type, an element, an entry of a list or an object; `meta` of
a type or of the whole source; the same lists under `extend` and `extend_elements`. The details are in [Types with a
schema](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#types-with-a-schema-adding-fields-later) and
[The layout of the form](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#the-layout-of-the-form).

## Every field

| Key | Meaning |
|---|---|
| `name` | its key in the page (`fields.<name>`): a letter, then letters, digits and `_` |
| `label`, `help` | what the form shows; written in English and translated under `translations` |
| `type` | its kind (below) |
| `required` | publishing refuses a page without it; not on a field added under `extend` |
| `default` | the value of a new page; it must suit the kind (`today`, `now` and `here` are presets, below) |
| `translate` | `false`: a translation shows the original's value (a name); `true`: one of its own. Unset: by the kind |
| `private` | `true`: the value stays on the server; templates read it, the JSON of a page, `/-/pages.json` (fields, filters, order) and the search leave it out |
| `group` | the tab of the form it is in, one of the type's `groups` (`{name, label, help}`); without it, the first |
| `width` | `1/2`, `1/3`, `2/3`, `1/4` or `3/4` of the form beside the others; on a narrow screen the whole width |
| `when` | shown, checked, searched and shown by `Env.Fields` only while other fields beside it have values (below) |
| `placeholder` | what the empty input of a `text`, `textarea`, `url`, `email`, `phone` or `number` shows |
| `schema`, `schema_values` | the property of schema.org it gives (`offers.url`, up to three deep), and its values mapped to those of schema.org (`{"true": "https://schema.org/SoldOut"}`); written for `article`, `event` and `venue` only |

`when` names fields of the same page, its metadata, or the same entry or object, and every one must match:
`{kind: part-time}`, `{kind: [part-time, full-time], open: true}`, `{kind: {is: [part-time, full-time]}}`,
`{kind: {not: volunteer}}`, `{hours: {more: 10, less: 40}}`. `{not: ""}` holds for a field filled in, `""` for an empty
one; only a number is `more` or `less`.

## Kinds and their options

| Kind | Holds | Options |
|---|---|---|
| `text` | a line of text | `min_length`, `max_length`, `pattern` (RE2, the whole text), `suggest` |
| `textarea` | several lines of plain text | `min_length`, `max_length` |
| `blocks` | running text: paragraphs, `##` and `###` headings, `>` quotes, lists, tables | `suggest: barriers` |
| `date`, `datetime` | `2026-10-24`, `2026-10-24T20:00` | `not_before` (another date field); `default: today`, for `datetime` also `now` |
| `time` | a time of day, `19:30` | |
| `number` | a number | `min`, `max`, `step` (from `min` or 0) |
| `range` | a number on a slider | `min`, `max` (0 and 100 without them), `step` (1 without it) |
| `boolean` | yes or no | |
| `select` | one of `options` | `options` (required), `labels` (option → text shown), `multiple: true` (a list of them), `colors` (option → `#rgb` or `#rrggbb`, where the choice is the color a theme gives the page; not with `multiple`) |
| `tags` | short texts, up to 50 of 80 characters | |
| `url` | `https://…`, `mailto:…`, `tel:…`, `ref:/page` | |
| `email`, `phone`, `color` | `ada@example.org`, `+49 30 1234`, `#1d5fa8` | |
| `image` | `ref:/media/photo.jpg` or `lib:/media/…` | give it a text field `<name>_alt` for its description |
| `references` | a list of pages (`ref:/…`) and files | `only` (`page` or `media`), `types` (page types), `min`, `max` (up to 100), `fill` (a text field that takes the title of the first page) |
| `referring` | no value: the pages of another type that name this page in a field of references, listed and changed in the form of either | `of: <type>.<field>` (that field of `references`; it may name pages of this type); only on a page type, not in an entry, an element or the metadata; no `required`, `min`, `max`, `default`, `fill` or `translate` |
| `list` | entries, each with the fields `fields` names and an `id` | `fields`, `groups`, `min`, `max` (up to 100); no `default` |
| `object` | one mapping of the fields `fields` names (an address) | `fields`; no `min`, `max` or `default` |
| `elements` | an area of content elements (`fields.elements` is the page's) | `types` (the elements it takes), `inherit: true` (pages below inherit it) |
| `directory` | a folder of the site, `/news` | `default: here` (the folder the page is made in) |
| `ratio`, `focus` | an aspect ratio (`16:9`), a focal point | |
| `repeat`, `date-notes` | the rule and the notes of a recurring event | |

`suggest` on a `text` offers names while it is typed: `types` (the page types of the site), `fields` or `date-fields`
(the fields of a type; `fields:<field>` of the type another field holds, one that suggests `types`), `form-fields`.

## Lists of entries and objects

* They nest three deep. Their fields take every kind but `directory`, `ratio`, `focus`, `repeat` and `date-notes`, and
  no field of an entry is called `id`.
* Every entry of a list has an `id`: a small letter, then three to fifteen small letters or digits. The editor and the
  API give one; a page file written by hand needs them, or publishing refuses it (`"Ingredients" entry 1: needs an id`).
* `required` asks for one entry at least, `min` for so many once there are entries. A translation has the texts of
  the entries of its original by their ids; order and other values come from the original.
* An object none of whose fields has a value is empty; its required fields are asked for once it has one.
* `schema` on a list makes every entry an object of that property, with the `schema` of its fields inside
  (`member` with `name` and `roleName`); on an object, one object (`address` with `streetAddress`).

## What checks a definition

* **Loading the extension** (`camus package pack`, an upload, the server): names, kinds, a `select` without
  `options`, options on the wrong kind, `min`/`max` of references and lists, a default that does not suit its kind,
  `schema` paths, `suggest`, `fill`, `not_before`, `of` of a `referring` field and where it stands, nesting, language
  codes of `translations`.
* **A site that uses it:** a `group` the type has no tab for, a `when` on a field that is not beside it or on a value a
  choice does not offer, `types` or a feed naming a type nobody defines, an element `category` nobody defines, a
  field or a tab that exists already, an added field that is `required`, an `of` that names no field of references
  of pages that may be of the type.
