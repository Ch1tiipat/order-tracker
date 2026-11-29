package mongorepo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"order-tracker/internal/order"
)

// newTestRepo connects to the MongoDB in MONGO_TEST_URI and gives each test
// its own database, dropped when the test ends. Without MONGO_TEST_URI the
// test is skipped, so `go test ./...` still works on a machine with no MongoDB.
func newTestRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("MONGO_TEST_URI")
	if uri == "" {
		t.Skip("MONGO_TEST_URI is not set; skipping MongoDB integration test")
	}

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatalf("random suffix: %v", err)
	}
	dbName := "it_orders_" + hex.EncodeToString(suffix)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Database(dbName).Drop(ctx); err != nil {
			t.Errorf("drop test database %s: %v", dbName, err)
		}
		_ = client.Disconnect(ctx)
	})

	repo := New(client, dbName, 5*time.Second)
	if err := repo.Ping(context.Background()); err != nil {
		t.Fatalf("ping MongoDB (check MONGO_TEST_URI and that the container runs): %v", err)
	}
	return repo
}

func TestRepoCreateThenGetReturnsSameOrder(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	want, err := order.New([]order.Item{
		{SKU: "BOOK-001", Qty: 2, UnitPriceSatang: 35_000},
		{SKU: "PEN_9", Qty: 3, UnitPriceSatang: 1_000},
	}, time.Now())
	if err != nil {
		t.Fatalf("order.New: %v", err)
	}

	id, err := repo.Create(ctx, want)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	want.ID = id
	// time.Time values are compared with Equal, which compares the instant.
	// reflect.DeepEqual would also compare internal fields of time.Time.
	if !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Errorf("times = %v / %v, want %v / %v", got.CreatedAt, got.UpdatedAt, want.CreatedAt, want.UpdatedAt)
	}
	got.CreatedAt, got.UpdatedAt = time.Time{}, time.Time{}
	want.CreatedAt, want.UpdatedAt = time.Time{}, time.Time{}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Get returned\n%+v\nwant\n%+v", got, want)
	}
}

func TestRepoGetUnknownIDReturnsNotFound(t *testing.T) {
	repo := newTestRepo(t)

	_, err := repo.Get(context.Background(), "ffffffffffffffffffffffff")
	if !errors.Is(err, order.ErrNotFound) {
		t.Errorf("error = %v, want order.ErrNotFound", err)
	}
}

func TestRepoGetMalformedIDReturnsInvalidID(t *testing.T) {
	repo := newTestRepo(t)

	_, err := repo.Get(context.Background(), "not-an-object-id")
	if !errors.Is(err, order.ErrInvalidID) {
		t.Errorf("error = %v, want order.ErrInvalidID", err)
	}
}
