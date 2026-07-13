package barq_test

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	barq "github.com/BarqDB/barq-go"
)

func ExampleResults_KNN() {
	dir, err := os.MkdirTemp("", "barq-go-example-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "example.barq")

	db, err := barq.Open(barq.Config{
		Path: path,
		Schema: barq.Schema{{
			Name:       "Document",
			PrimaryKey: "id",
			Properties: []barq.Property{
				{Name: "id", Type: barq.TypeInt},
				{
					Name:       "embedding",
					Type:       barq.TypeFloat32,
					Collection: barq.CollectionList,
					Vector: &barq.VectorIndexConfig{
						Dimensions: 2,
						Metric:     barq.MetricCosine,
					},
				},
			},
		}},
	})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	var object *barq.Object
	err = db.Write(func(tx *barq.Tx) error {
		var createErr error
		object, createErr = tx.Create("Document", map[string]any{
			"id":        1,
			"embedding": []float32{1, 0},
		})
		return createErr
	})
	if err != nil {
		log.Fatal(err)
	}
	defer object.Close()

	all, err := db.All("Document")
	if err != nil {
		log.Fatal(err)
	}
	defer all.Close()
	nearest, err := all.KNN("embedding", []float32{1, 0}, barq.KNNOptions{K: 1, Exact: true})
	if err != nil {
		log.Fatal(err)
	}
	defer nearest.Close()

	fmt.Println(nearest.Len())
	// Output: 1 <nil>
}
