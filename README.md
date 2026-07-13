# Barq Go

Go client for [barq-core](https://github.com/BarqDB/barq-core). It uses cgo over
the stable C API and includes vector indexes and vector search from the first
release.

## Current scope

- Schema-based open and create
- Serialized, thread-safe database access
- Write transactions
- Int, bool, string, binary, float32, float64, and float32-list properties
- Query-language filtering
- HNSW index creation, config reading, rebuilding, and removal
- Approximate, exact, and filtered nearest-neighbour search

## Build

The native library is built from the pinned `external/core` submodule.

> **Note:** a plain `go get github.com/BarqDB/barq-go` cannot build this
> module on its own — Go module archives do not include git submodules, and
> the cgo link flags point into `external/core/build-go`. Work from a clone
> (or a `replace` directive pointing at one):

```sh
git clone --recurse-submodules https://github.com/BarqDB/barq-go
cd barq-go
make native
go test ./...
```

Or run both native and Go builds with:

```sh
make test
```

Supported build hosts currently are macOS and Linux with cgo enabled. You need
CMake, a C/C++ toolchain, and the platform dependencies required by barq-core.

## Vector search

```go
schema := barq.Schema{{
    Name:       "Document",
    PrimaryKey: "id",
    Properties: []barq.Property{
        {Name: "id", Type: barq.TypeInt},
        {
            Name:       "embedding",
            Type:       barq.TypeFloat32,
            Collection: barq.CollectionList,
            Vector: &barq.VectorIndexConfig{
                Dimensions:     384,
                Metric:         barq.MetricCosine,
                Encoding:       barq.EncodingSQ8,
                M:              16,
                EFConstruction: 200,
                EFSearch:       64,
            },
        },
    },
}}

db, err := barq.Open(barq.Config{Path: "documents.barq", Schema: schema})
if err != nil {
    log.Fatal(err)
}
defer db.Close()

all, err := db.All("Document")
if err != nil {
    log.Fatal(err)
}
defer all.Close()

nearest, err := all.KNN("embedding", queryVector, barq.KNNOptions{K: 10})
if err != nil {
    log.Fatal(err)
}
defer nearest.Close()
```

Vector indexes are local database state. They are not included in sync data.

## Threading and handles

Each `DB` owns one locked OS thread. Public operations can be called from any
goroutine and are sent to that thread. A `Write` callback already runs on the
database thread, so use its `Tx` argument inside the callback.

`Object` and `Results` own native handles. Close them before closing the DB.
