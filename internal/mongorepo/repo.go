// Package mongorepo stores orders in MongoDB. It implements the
// httpapi.Repository and httpapi.Pinger interfaces, and worker.OrderStore.
package mongorepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"order-tracker/internal/order"
)

const collectionName = "orders"

// orderDoc is the document shape in the "orders" collection (see README).
type orderDoc struct {
	ID          bson.ObjectID `bson:"_id"`
	Items       []itemDoc     `bson:"items"`
	TotalSatang int64         `bson:"totalSatang"`
	Status      string        `bson:"status"`
	CreatedAt   time.Time     `bson:"createdAt"`
	UpdatedAt   time.Time     `bson:"updatedAt"`
}

type itemDoc struct {
	SKU             string `bson:"sku"`
	Qty             int64  `bson:"qty"`
	UnitPriceSatang int64  `bson:"unitPriceSatang"`
}

// Repo reads and writes orders.
type Repo struct {
	client  *mongo.Client
	orders  *mongo.Collection
	timeout time.Duration
}

// New creates a Repo for the given database. timeout limits every call
// to MongoDB, so a slow or unreachable database cannot hang a request.
func New(client *mongo.Client, database string, timeout time.Duration) *Repo {
	return &Repo{
		client:  client,
		orders:  client.Database(database).Collection(collectionName),
		timeout: timeout,
	}
}

// Create inserts o with a new ObjectId and returns that id as hex.
func (r *Repo) Create(ctx context.Context, o order.Order) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	doc := toDoc(o)
	doc.ID = bson.NewObjectID()
	if _, err := r.orders.InsertOne(ctx, doc); err != nil {
		return "", fmt.Errorf("insert order: %w", err)
	}
	return doc.ID.Hex(), nil
}

// Get loads one order. It returns order.ErrInvalidID for a malformed id
// and order.ErrNotFound when no document matches.
func (r *Repo) Get(ctx context.Context, id string) (order.Order, error) {
	objectID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return order.Order{}, order.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	var doc orderDoc
	err = r.orders.FindOne(ctx, bson.D{{Key: "_id", Value: objectID}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return order.Order{}, order.ErrNotFound
	}
	if err != nil {
		return order.Order{}, fmt.Errorf("find order %s: %w", id, err)
	}
	return fromDoc(doc), nil
}

// MarkProcessed changes the order from pending to processed and reports
// whether this call changed it. It returns false, nil when the order is
// not pending any more (an earlier event already processed it) or does
// not exist.
//
// The check and the change are one UpdateOne: the filter only matches a
// pending document, and MongoDB applies a single-document write atomically.
// Two workers handling the same event at once therefore cannot both
// change the order; the second one simply matches nothing.
func (r *Repo) MarkProcessed(ctx context.Context, id string, now time.Time) (bool, error) {
	objectID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return false, order.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	filter := bson.D{
		{Key: "_id", Value: objectID},
		{Key: "status", Value: order.StatusPending},
	}
	update := bson.D{{Key: "$set", Value: bson.D{
		{Key: "status", Value: order.StatusProcessed},
		{Key: "updatedAt", Value: now.UTC().Truncate(time.Millisecond)},
	}}}
	result, err := r.orders.UpdateOne(ctx, filter, update)
	if err != nil {
		return false, fmt.Errorf("mark order %s processed: %w", id, err)
	}
	// The filter only matches pending orders and the update always sets a
	// different status, so ModifiedCount equals MatchedCount here (0 or 1).
	return result.ModifiedCount == 1, nil
}

// Exists reports whether an order with this id exists. The worker uses it
// only to write a clearer log line after MarkProcessed returned false; it
// does not decide anything with it.
func (r *Repo) Exists(ctx context.Context, id string) (bool, error) {
	objectID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return false, order.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	n, err := r.orders.CountDocuments(ctx, bson.D{{Key: "_id", Value: objectID}}, options.Count().SetLimit(1))
	if err != nil {
		return false, fmt.Errorf("count order %s: %w", id, err)
	}
	return n > 0, nil
}

// Ping checks that the primary answers within the timeout.
func (r *Repo) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	return r.client.Ping(ctx, readpref.Primary())
}

func toDoc(o order.Order) orderDoc {
	items := make([]itemDoc, len(o.Items))
	for i, it := range o.Items {
		items[i] = itemDoc{SKU: it.SKU, Qty: it.Qty, UnitPriceSatang: it.UnitPriceSatang}
	}
	return orderDoc{
		Items:       items,
		TotalSatang: o.TotalSatang,
		Status:      o.Status,
		CreatedAt:   o.CreatedAt,
		UpdatedAt:   o.UpdatedAt,
	}
}

func fromDoc(d orderDoc) order.Order {
	items := make([]order.Item, len(d.Items))
	for i, it := range d.Items {
		items[i] = order.Item{SKU: it.SKU, Qty: it.Qty, UnitPriceSatang: it.UnitPriceSatang}
	}
	return order.Order{
		ID:          d.ID.Hex(),
		Items:       items,
		TotalSatang: d.TotalSatang,
		Status:      d.Status,
		CreatedAt:   d.CreatedAt.UTC(),
		UpdatedAt:   d.UpdatedAt.UTC(),
	}
}
