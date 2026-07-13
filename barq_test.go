package barq

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
)

func vectorTestSchema() Schema {
	return Schema{{
		Name:       "Document",
		PrimaryKey: "id",
		Properties: []Property{
			{Name: "id", Type: TypeInt},
			{Name: "category", Type: TypeInt},
			{Name: "title", Type: TypeString},
			{
				Name:       "embedding",
				Type:       TypeFloat32,
				Collection: CollectionList,
				Vector: &VectorIndexConfig{
					Dimensions:     2,
					Metric:         MetricL2,
					Encoding:       EncodingSQ8,
					M:              8,
					EFConstruction: 32,
					EFSearch:       16,
					BuildThreads:   1,
				},
			},
		},
	}}
}

func openVectorTestDB(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(Config{Path: path, Schema: vectorTestSchema()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	return db
}

func seedDocuments(t *testing.T, db *DB) {
	t.Helper()
	var objects []*Object
	err := db.Write(func(tx *Tx) error {
		rows := []map[string]any{
			{"id": 1, "category": 1, "title": "first", "embedding": []float32{1, 0}},
			{"id": 2, "category": 1, "title": "second", "embedding": []float32{0.8, 0.2}},
			{"id": 3, "category": 2, "title": "third", "embedding": []float32{0, 1}},
			{"id": 4, "category": 2, "title": "fourth", "embedding": []float32{-1, 0}},
		}
		for _, row := range rows {
			object, err := tx.Create("Document", row)
			if err != nil {
				return err
			}
			objects = append(objects, object)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, object := range objects {
		if err := object.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func resultIDs(t *testing.T, results *Results) []int64 {
	t.Helper()
	count, err := results.Len()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]int64, count)
	for index := 0; index < count; index++ {
		object, err := results.At(index)
		if err != nil {
			t.Fatal(err)
		}
		value, err := object.Get("id")
		if err != nil {
			t.Fatal(err)
		}
		out[index] = value.(int64)
		if err := object.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestVectorSearchFromFirstOpen(t *testing.T) {
	db := openVectorTestDB(t, filepath.Join(t.TempDir(), "vectors.barq"))
	seedDocuments(t, db)

	has, err := db.HasVectorIndex("Document", "embedding")
	if err != nil {
		t.Fatal(err)
	}
	if !has {
		t.Fatal("vector index was not created")
	}
	config, err := db.GetVectorIndexConfig("Document", "embedding")
	if err != nil {
		t.Fatal(err)
	}
	if config.Dimensions != 2 || config.Metric != MetricL2 || config.Encoding != EncodingSQ8 ||
		config.M != 8 || config.EFConstruction != 32 || config.EFSearch != 16 || config.BuildThreads != 1 {
		t.Fatalf("unexpected config: %+v", config)
	}

	all, err := db.All("Document")
	if err != nil {
		t.Fatal(err)
	}
	defer all.Close()

	approximate, err := all.KNN("embedding", []float32{0.95, 0.05}, KNNOptions{K: 2, EF: 16})
	if err != nil {
		t.Fatal(err)
	}
	if count, err := approximate.Len(); err != nil || count != 2 {
		t.Fatalf("approximate count = %d, err = %v", count, err)
	}
	if err := approximate.Close(); err != nil {
		t.Fatal(err)
	}

	exact, err := all.KNN("embedding", []float32{0.95, 0.05}, KNNOptions{K: 2, Exact: true})
	if err != nil {
		t.Fatal(err)
	}
	ids := resultIDs(t, exact)
	if ids[0] != 1 || ids[1] != 2 {
		t.Fatalf("exact ids = %v", ids)
	}
	if err := exact.Close(); err != nil {
		t.Fatal(err)
	}

	filtered, err := all.Filter("category == 2")
	if err != nil {
		t.Fatal(err)
	}
	nearest, err := filtered.KNN("embedding", []float32{0, 1}, KNNOptions{K: 1, Exact: true})
	if err != nil {
		t.Fatal(err)
	}
	ids = resultIDs(t, nearest)
	if len(ids) != 1 || ids[0] != 3 {
		t.Fatalf("filtered ids = %v", ids)
	}
	if err := nearest.Close(); err != nil {
		t.Fatal(err)
	}
	if err := filtered.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := all.KNN("embedding", []float32{1}, KNNOptions{K: 1}); err == nil {
		t.Fatal("expected invalid dimension error")
	}
}

func TestRebuildAndRemoveVectorIndex(t *testing.T) {
	db := openVectorTestDB(t, filepath.Join(t.TempDir(), "maintenance.barq"))
	seedDocuments(t, db)

	if err := db.Write(func(tx *Tx) error {
		return tx.RebuildVectorIndex("Document", "embedding")
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Write(func(tx *Tx) error {
		return tx.RemoveVectorIndex("Document", "embedding")
	}); err != nil {
		t.Fatal(err)
	}
	has, err := db.HasVectorIndex("Document", "embedding")
	if err != nil {
		t.Fatal(err)
	}
	if has {
		t.Fatal("vector index was not removed")
	}
}

func TestVectorInputValidation(t *testing.T) {
	db := openVectorTestDB(t, filepath.Join(t.TempDir(), "validation.barq"))

	err := db.Write(func(tx *Tx) error {
		_, err := tx.Create("Document", map[string]any{
			"id": 1, "category": 1, "title": "short", "embedding": []float32{1},
		})
		return err
	})
	if err == nil {
		t.Fatal("expected a vector dimension error")
	}

	err = db.Write(func(tx *Tx) error {
		_, err := tx.Create("Document", map[string]any{
			"id": 2, "category": 1, "title": "nan", "embedding": []float32{float32(math.NaN()), 0},
		})
		return err
	})
	if err == nil {
		t.Fatal("expected a non-finite vector error")
	}
}

func TestCRUDAndScalarValues(t *testing.T) {
	db, err := Open(Config{
		Path: filepath.Join(t.TempDir(), "crud.barq"),
		Schema: Schema{{
			Name:       "Item",
			PrimaryKey: "id",
			Properties: []Property{
				{Name: "id", Type: TypeString},
				{Name: "active", Type: TypeBool},
				{Name: "name", Type: TypeString},
				{Name: "data", Type: TypeBinary},
				{Name: "score", Type: TypeFloat32},
				{Name: "weight", Type: TypeFloat64},
				{Name: "values", Type: TypeFloat32, Collection: CollectionList},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var created *Object
	var staleTx *Tx
	err = db.Write(func(tx *Tx) error {
		staleTx = tx
		created, err = tx.Create("Item", map[string]any{
			"id": "one", "active": true, "name": "", "data": []byte{},
			"score": float32(1.5), "weight": 2.5, "values": []float32{1, 2},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := staleTx.Create("Item", map[string]any{"id": "stale"}); err == nil {
		t.Fatal("expected an inactive transaction error")
	}
	if err := created.Close(); err != nil {
		t.Fatal(err)
	}

	item, found, err := db.Find("Item", "one")
	if err != nil || !found {
		t.Fatalf("find: found=%v err=%v", found, err)
	}
	if value, err := item.Get("name"); err != nil || value != "" {
		t.Fatalf("empty string = %#v, err=%v", value, err)
	}
	if value, err := item.Get("data"); err != nil || len(value.([]byte)) != 0 {
		t.Fatalf("empty binary = %#v, err=%v", value, err)
	}
	if value, err := item.Get("active"); err != nil || value != true {
		t.Fatalf("active = %#v, err=%v", value, err)
	}
	if value, err := item.Get("score"); err != nil || value != float32(1.5) {
		t.Fatalf("score = %#v, err=%v", value, err)
	}
	if value, err := item.Get("weight"); err != nil || value != 2.5 {
		t.Fatalf("weight = %#v, err=%v", value, err)
	}
	if value, err := item.Get("values"); err != nil || len(value.([]float32)) != 2 {
		t.Fatalf("values = %#v, err=%v", value, err)
	}

	err = db.Write(func(tx *Tx) error {
		if err := tx.Set(item, "name", "updated"); err != nil {
			return err
		}
		value, err := tx.Get(item, "name")
		if err != nil {
			return err
		}
		if value != "updated" {
			return errors.New("updated value was not visible inside the transaction")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if value, err := item.Get("name"); err != nil || value != "updated" {
		t.Fatalf("updated name = %#v, err=%v", value, err)
	}

	if err := db.Write(func(tx *Tx) error { return tx.Delete(item) }); err != nil {
		t.Fatal(err)
	}
	if _, found, err := db.Find("Item", "one"); err != nil || found {
		t.Fatalf("find deleted: found=%v err=%v", found, err)
	}
}

func TestVectorConfigSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reopen.barq")
	db, err := Open(Config{Path: path, Schema: vectorTestSchema()})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(Config{Path: path, Schema: vectorTestSchema()})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	config, err := db.GetVectorIndexConfig("Document", "embedding")
	if err != nil {
		t.Fatal(err)
	}
	if config.Dimensions != 2 || config.Metric != MetricL2 || config.Encoding != EncodingSQ8 ||
		config.M != 8 || config.EFConstruction != 32 || config.EFSearch != 16 {
		t.Fatalf("persisted config after reopen = %+v", config)
	}
}
