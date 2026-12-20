package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type nodeHistoryQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *PostgresStore) NodeHistory(
	ctx context.Context,
	id string,
	version int,
) (NodeHistory, error) {
	return postgresNodeHistory(ctx, s.db, id, version)
}

func postgresNodeHistory(
	ctx context.Context,
	q nodeHistoryQuery,
	id string,
	version int,
) (NodeHistory, error) {
	var head int64
	var raw []byte
	err := q.QueryRowContext(ctx, `SELECT sequence,node_history FROM runloom_definition_commits
		WHERE definition_id=$1 AND ($2::integer=0 OR published_version=$2) ORDER BY sequence DESC `+
		`LIMIT 1`, id, version).Scan(
		&head,
		&raw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var nodes NodeHistory
	if raw != nil {
		err = json.Unmarshal(raw, &nodes)
		return nodes, err
	}
	// Old installs have workflow snapshots but no per-node stamps. Stream these
	// once on the first new save. Mixed-version writers can also leave gaps.
	rows, err := q.QueryContext(
		ctx,
		`SELECT actor,created_at,body,node_history FROM runloom_definition_commits
		WHERE definition_id=$1 AND sequence <= $2 ORDER BY sequence`,
		id,
		head,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c DefinitionCommit
		var at time.Time
		var body, history []byte
		if err = rows.Scan(&c.Actor, &at, &body, &history); err != nil {
			return nil, err
		}
		if history != nil {
			if err = json.Unmarshal(history, &c.NodeHistory); err != nil {
				return nil, err
			}
		} else if err = json.Unmarshal(body, &c.Body); err != nil {
			return nil, err
		}
		c.CreatedAt = at.UTC().Format(time.RFC3339Nano)
		nodes = legacyNodes(nodes, c)
	}
	return nodes, rows.Err()
}

func (s *MongoStore) NodeHistory(ctx context.Context, id string, version int) (NodeHistory, error) {
	filter := bson.M{"definition_id": id}
	if version > 0 {
		filter["published_version"] = version
	}
	var head bson.M
	err := s.commits.FindOne(
		ctx,
		filter,
		options.FindOne().SetSort(bson.D{{Key: "sequence", Value: -1}}).SetProjection(bson.M{
			"sequence":     1,
			"node_history": 1,
		}),
	).
		Decode(&head)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var nodes NodeHistory
	if head["node_history"] != nil {
		err = fromJSONValue(head["node_history"], &nodes)
		return nodes, err
	}
	cursor, err := s.commits.Find(
		ctx,
		bson.M{"definition_id": id, "sequence": bson.M{"$lte": head["sequence"]}},
		options.Find().SetSort(bson.D{{Key: "sequence", Value: 1}}),
	)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	for cursor.Next(ctx) {
		var doc bson.M
		if err = cursor.Decode(&doc); err != nil {
			return nil, err
		}
		var c DefinitionCommit
		if err = fromJSONValue(doc, &c); err != nil {
			return nil, err
		}
		nodes = legacyNodes(nodes, c)
	}
	return nodes, cursor.Err()
}
