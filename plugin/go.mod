// The package for a plugin in Go (docs/PLUGINS.md) is a module of its own, so that go get takes only it and not the
// module of Camus with its dependencies, its demo content and its documents. It needs nothing but the standard library,
// and Go 1.22 for the patterns of net/http. Camus takes it from this directory (the replace in ../go.mod); a release
// tags it plugin/v<version> on the commit it tags v<version>.
module github.com/camus-cms/camus/plugin

go 1.22.0
