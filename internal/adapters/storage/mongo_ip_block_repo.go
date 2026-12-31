package storage

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/abdulshakoor02/goCrmBackend/internal/core/domain"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/ports"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type MongoIPBlockRepository struct {
	collection *mongo.Collection
}

func NewMongoIPBlockRepository(db *mongo.Database) *MongoIPBlockRepository {
	return &MongoIPBlockRepository{collection: db.Collection("ip_blocks")}
}

func (r *MongoIPBlockRepository) Create(ctx context.Context, block *domain.IPBlock) error {
	_, err := r.collection.InsertOne(ctx, block)
	return err
}

func (r *MongoIPBlockRepository) List(ctx context.Context, req ports.IPBlockListRequest) ([]*domain.IPBlock, int64, error) {
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}

	query := bson.M{}
	if search := strings.TrimSpace(req.Search); search != "" {
		query["ip"] = bson.M{"$regex": regexp.QuoteMeta(search), "$options": "i"}
	}

	switch req.Status {
	case "active":
		query["unblocked_at"] = bson.M{"$exists": false}
		query["blocked_until"] = bson.M{"$gt": now}
	case "expired":
		query["unblocked_at"] = bson.M{"$exists": false}
		query["blocked_until"] = bson.M{"$lte": now}
	case "unblocked":
		query["unblocked_at"] = bson.M{"$ne": nil}
	}

	total, err := r.collection.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	findOptions := options.Find()
	findOptions.SetSkip(req.Offset)
	findOptions.SetLimit(req.Limit)
	findOptions.SetSort(bson.D{{Key: "blocked_at", Value: -1}})

	cursor, err := r.collection.Find(ctx, query, findOptions)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	var blocks []*domain.IPBlock
	if err := cursor.All(ctx, &blocks); err != nil {
		return nil, 0, err
	}
	return blocks, total, nil
}

func (r *MongoIPBlockRepository) ListActive(ctx context.Context, now time.Time) ([]*domain.IPBlock, error) {
	filter := bson.M{
		"unblocked_at":  bson.M{"$exists": false},
		"blocked_until": bson.M{"$gt": now},
	}
	cursor, err := r.collection.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var blocks []*domain.IPBlock
	if err := cursor.All(ctx, &blocks); err != nil {
		return nil, err
	}
	return blocks, nil
}

func (r *MongoIPBlockRepository) MarkUnblocked(ctx context.Context, ip string, now time.Time, unblockedBy string) (int64, error) {
	filter := bson.M{
		"ip":            ip,
		"unblocked_at":  bson.M{"$exists": false},
		"blocked_until": bson.M{"$gt": now},
	}
	update := bson.M{
		"$set": bson.M{
			"unblocked_at": now,
			"unblocked_by": unblockedBy,
			"updated_at":   now,
		},
	}
	result, err := r.collection.UpdateMany(ctx, filter, update)
	if err != nil {
		return 0, err
	}
	return result.ModifiedCount, nil
}

func (r *MongoIPBlockRepository) CountActive(ctx context.Context, now time.Time) (int64, error) {
	filter := bson.M{
		"unblocked_at":  bson.M{"$exists": false},
		"blocked_until": bson.M{"$gt": now},
	}
	return r.collection.CountDocuments(ctx, filter)
}

func (r *MongoIPBlockRepository) CountAll(ctx context.Context) (int64, error) {
	return r.collection.CountDocuments(ctx, bson.M{})
}
