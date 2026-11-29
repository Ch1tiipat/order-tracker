package mongorepo

import (
	"context"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// This test needs no MongoDB. It points the driver at a port where nothing
// listens and checks that Ping gives up after the Repo timeout instead of
// waiting for the driver's much longer default server selection timeout.
func TestPingStopsAtRepoTimeout(t *testing.T) {
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:1"))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })

	repo := New(client, "unused", 300*time.Millisecond)

	start := time.Now()
	err = repo.Ping(context.Background())
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Ping returned nil, want an error: nothing listens on port 1")
	}
	if elapsed > 3*time.Second {
		t.Errorf("Ping took %v, want about 300ms: the timeout was not applied", elapsed)
	}
}
