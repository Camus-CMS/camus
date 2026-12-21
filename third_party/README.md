# Third-party code with changes of Camus

## go-yaml

`go-yaml` is a copy of the YAML library [github.com/goccy/go-yaml](https://github.com/goccy/go-yaml) 1.15.13 (MIT License,
`go-yaml/LICENSE`): its Go sources without the tests, which `go.mod` takes in place of the module (`replace`). Two changes,
marked "Changed for Camus":

* `scanner/context.go`, `firstLineIndentColumnByOpt`: a block scalar without an indentation indicator (`body: |`) returns 0
  straight away. Before, the scanner asked `strconv.ParseInt("")` for every character of such a text, and each call allocated
  an error: 48 bytes per character. A page with 2,100 characters of text cost 127 KB and 2,241 allocations to parse, now
  31 KB and 239, and it parses in 60 % of the time. A publish of 2,800 pages allocated 1.25 GB, two thirds of it these
  errors; now 450 MB.
* `aliases.go`, called by `parse` and `DecodeFromNodeContext` in `decode.go`: a document whose aliases, written out, add
  more than 100,000 values (or ten times its own, where that is more) is refused before it is decoded
  (`ErrExcessiveAliasing`). The decoder gives an alias the value of its anchor, shared, so such a document (a "billion
  laughs") decoded fast, but every walk through its values went through every copy: 477 bytes of a page made 100 MB of
  JSON, and an editor could stop the editorial server with one.

`TestParseAllocatesLittle` and `TestADocumentWhoseAliasesWouldMakeItHugeIsRefused` (`internal/model`) fail when a change
is lost. To take a newer version: copy its sources the same way (`*.go` but `*_test.go` and `testdata`, `LICENSE`,
`go.mod`), keep `aliases.go`, make the changes again unless the version has them, and set the version here and in
`go.mod`.

## acmetest

`acmetest` is a copy of the test CA of ACME of [golang.org/x/crypto](https://pkg.go.dev/golang.org/x/crypto) 0.58.0
(BSD License, `acmetest/LICENSE`): `acme/autocert/internal/acmetest/ca.go`, which an `internal` package keeps from other
modules. The tests of `tls.acme` (`internal/app`) get their certificates from it, by both challenges, through the ports of
the server. One change, marked "Changed for Camus": `StartTLS` and `Certificate`, a CA whose own address speaks HTTPS, for
`tls.acme.ca`. To take a newer version: copy the file again, make the change again, and set the version here.

## pdf

`pdf` is a copy of the PDF reader [github.com/ledongthuc/pdf](https://github.com/ledongthuc/pdf)
v0.0.0-20261020125853-5e46805f718e (BSD License, `pdf/LICENSE`): its Go sources without the tests, which `go.mod` takes in
place of the module (`replace`). The search reads the text of the PDFs of a site with it (`internal/filetext`). Its changes,
marked "Changed for Camus":

* `page.go`, `getEncoder`: a font with a ToUnicode map decodes its codes by that map, whatever its encoding says, as the PDF
  specification wants it (9.10.2). Before, an encoding with Differences of its own came first, and the Type3 fonts Chrome
  writes (glyph names such as `/g1`) gave nonsense: a PDF printed from a browser had no text the search could find.
* No circle without end. `read.go`: a `/Prev` back to a table of objects read before ends the chain
  (`readPrevXrefs`); an `/Extends` back to an object stream searched before ends the search, and the list of an object
  stream ends with the stream, whatever its `/N` says (`resolve`); `resolve` goes 32 levels deep in itself at most
  (`maxResolveDepth`): an object stream that holds the object looked up in it, or names one of its own objects in `/N`,
  ended the program with a stack overflow. `page.go`: a node of the tree of pages is entered once (`Page`), a node above
  a page asked once (`findInherited`), and a file has at most as many pages as objects (`NumPage`). Each of these
  PDFs, a few hundred bytes, was read without end before.
* No more memory than a reader can give. `read.go`: the numbers of the objects of a file are below 8,388,608 (the limit
  of the PDF specification) and below its size in bytes, but 65,536 in any file (`maxObjects`, for a table of objects
  and its `/Size`), a field of a row of a table stream has 8 bytes at most, a predictor 1 MB of `/Columns`
  (`maxColumns`). `page.go`: the count before `beginbfchar`, `beginbfrange` and `begincodespacerange` of a map of codes
  is at most what stands on the stack (`readCmap`). `lex.go`: a token and an object are 8 MB at most, as the buffer
  counts them, 32 bytes a token and the bytes of a text (`maxObject`). `ps.go`: `Interpret` holds as much at most on its
  stack and in its dictionaries (`maxHeld`). Each of these, a PDF of a few bytes, asked for hundreds of megabytes before,
  a few for terabytes. And `Value.Ref` names the object a value was read from, so that Camus reads a font once.

`TestTheTextOfAPDF` and `TestThePDFOfAChromeReads` fail when the change of the ToUnicode map is lost,
`TestAPDFThatLeadsInCirclesIsReadToItsEnd` when one of the circles is back, `TestAPDFAsksForLittleMemory` when a
bound of memory is lost (`internal/filetext`). To take a newer
version: copy its sources the same way (`*.go` but `*_test.go`, `LICENSE`, `go.mod`), make the changes again unless the
version has them, and set the version here and in `go.mod`.

## avif

`avif` is a copy of the AVIF codec [github.com/gen2brain/avif](https://github.com/gen2brain/avif) 0.6.0 (MIT License,
`avif/LICENSE`; libavif and aom under `avif/lib/LICENSE.libavif` and `avif/lib/LICENSE.aom`): its Go sources without the
tests, and of `lib` the WebAssembly module it embeds (`avif.wasm.gz`), which `go.mod` takes in place of the module
(`replace`). The image variants encode AVIF with it, and decode it (`internal/media`), where the system has no libavif.
Left out: the module translated to Go for the build tag `wasm2go` (`libavif.go`, 15 MB, and `avif_wasm2go.go`), which
Camus does not build with. Its change, marked "Changed for Camus":

* `memory.go`, `memory_mapped.go`, `memory_slice.go`, the three `ctx` of `decode`, `encode` and `encodeAnimation` and
  the `Pix` of `decode` in `avif_wazero.go`: on Linux and macOS the module keeps its linear memory in pages mapped from
  the system (`withMemory`), not in a slice of Go. wazero appended to that slice at each growth, a new slice and a copy
  each time, and an encoding of a photo 1280 pixels wide allocated 221 MB of the heap, now 4 MB. A publish of the photos
  of the site of a club, on two cores with `GOMEMLIMIT=700MiB`, allocated 163 GB, two thirds of it this memory, and the
  server took up to 1.4 GB from the system; now 44 GB and 685 MB, and the publish took a fifth less time. The pages go
  back to the system when the module is closed, not when the garbage collector finds them. So `decode` in
  `avif_wazero.go` copies the pixels of an image of 8 bits out of that memory; before, the image kept a slice of it,
  which in a slice of Go stayed as long as the image.

`TestAVIFEncodingKeepsItsMemoryOutOfTheHeap` (`internal/media`) fails when the memory is in the heap again,
`TestAnAVIFDecodesToPixelsOfItsOwn` ends with a fault when the copy is lost. To take a newer version: copy its sources
the same way (`*.go` but `*_test.go`, `avif_wasm2go.go` and `libavif.go`, `LICENSE`, `go.mod`, `lib/avif.wasm.gz` and
the licenses in `lib`), keep the three files `memory*.go`, make the changes of `avif_wazero.go` again, and set the
version here, in `THIRD_PARTY_NOTICES.md` and in `go.mod`.
