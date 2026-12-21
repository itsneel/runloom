package store

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/itsneel/runloom/management/internal/config"
	"github.com/itsneel/runloom/management/internal/recordset"
)

type MongoStore struct {
	ownsClient bool
	*promptStore
	*projectStore
	projects *mongo.Collection
	client   *mongo.Client
	database *mongo.Database
	usage    *mongo.Collection
}

func NewMongo(ctx context.Context, url, databaseName string) (*MongoStore, error) {
	return NewMongoTeam(ctx, url, databaseName, "")
}

func NewMongoTeam(ctx context.Context, url, databaseName, prefix string) (*MongoStore, error) {
	opts := options.Client().ApplyURI(url)
	if opts.AppName == nil {
		opts.SetAppName("runloom-management")
	}
	opts.SetMaxPoolSize(config.MongoPoolSize(opts.MaxPoolSize))
	opts.SetMaxConnIdleTime(config.MongoIdleTime(opts.MaxConnIdleTime))
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, err
	}
	if err := client.Ping(ctx, nil); err != nil {
		return nil, errors.Join(err, client.Disconnect(context.WithoutCancel(ctx)))
	}
	store, err := bindMongo(ctx, client.Database(databaseName), prefix)
	if err != nil {
		return nil, errors.Join(err, client.Disconnect(context.WithoutCancel(ctx)))
	}
	store.ownsClient = true
	return store, nil
}

// bindMongo creates a collection view. Only the application store owns the driver client.
func bindMongo(ctx context.Context, database *mongo.Database, prefix string) (*MongoStore, error) {
	client := database.Client()
	store := &MongoStore{
		projects: database.Collection(prefix + "metadata_entities"),
		client:   client,
		database: database,
		usage:    database.Collection(prefix + "llm_usage"),
	}
	_, err := store.projects.Indexes().
		CreateOne(ctx, mongo.IndexModel{
			Keys: bson.D{{Key: "scope", Value: 1}, {Key: "key", Value: 1}},
		})
	if err != nil {
		return nil, err
	}
	store.projectStore = newProjectStore(store.readProjects, store.swapProjects, nil)
	store.promptStore = &promptStore{repo: recordset.Mongo(store.client, store.projects, "prompts")}
	if err := store.createIndexes(ctx); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *MongoStore) createIndexes(ctx context.Context) error {
	if _, err := s.usage.Indexes().
		CreateOne(
			ctx,
			mongo.IndexModel{Keys: bson.D{{Key: "ancestors", Value: 1}, {Key: "_id", Value: 1}}},
		); err != nil {
		return err
	}
	if _, err := s.usage.Indexes().
		CreateOne(
			ctx,
			mongo.IndexModel{
				Keys: bson.D{{Key: "body.started_at", Value: 1}, {Key: "_id", Value: 1}},
			},
		); err != nil {
		return err
	}
	return nil
}
func (s *MongoStore) Driver() string { return "mongodb" }

func (s *MongoStore) Health(ctx context.Context) bool { return s.client.Ping(ctx, nil) == nil }

// Close disconnects the client only for the store that opened it.
func (s *MongoStore) Close(ctx context.Context) error {
	if s.ownsClient {
		return s.client.Disconnect(ctx)
	}
	return nil
}
