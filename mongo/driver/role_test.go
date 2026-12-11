package driver

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// usersInfoNotFound is how a service that does not implement usersInfo, such
// as Oracle Database API for MongoDB, refuses it. MongoDB answers a command it
// does not know with the same code and name (TestQueryError holds the code
// against the pinned server).
var usersInfoNotFound = mongo.CommandError{Code: 59, Name: "CommandNotFound", Message: "Unknown command usersInfo."}

// usersInfoClient answers the commands SyncInstance runs, refusing usersInfo
// with err, and embeds the client interface for the calls it does not make.
type usersInfoClient struct {
	client
	err       error
	databases []string
}

func (c usersInfoClient) RunCommand(_ context.Context, _ string, command bson.D) (bson.M, error) {
	switch command[0].Key {
	case "buildInfo":
		return bson.M{"version": "8.0.0"}, nil
	case "usersInfo":
		return nil, c.err
	}
	return nil, fmt.Errorf("unexpected command %q", command[0].Key)
}

func (c usersInfoClient) ListDatabaseNames(context.Context) ([]string, error) {
	return c.databases, nil
}

// TestSyncInstanceWithoutUsersInfo syncs a server that does not implement
// usersInfo: the instance has no users, and its version and databases are
// still read.
func TestSyncInstanceWithoutUsersInfo(t *testing.T) {
	d := &Driver{client: usersInfoClient{err: usersInfoNotFound, databases: []string{"admin", "orders"}}}
	instance, err := d.SyncInstance(context.Background())
	require.NoError(t, err)
	require.Equal(t, "8.0.0", instance.Version)
	require.Len(t, instance.Databases, 1)
	require.Equal(t, "orders", instance.Databases[0].Name)
	require.Empty(t, instance.Roles)
}

// TestGetInstanceRolesSkipsOnlyTheRefusalsItKnows holds which usersInfo
// failures leave the user list empty and which fail the sync.
func TestGetInstanceRolesSkipsOnlyTheRefusalsItKnows(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{name: "command not found", err: usersInfoNotFound},
		{name: "command not found by name only", err: mongo.CommandError{Name: "CommandNotFound", Message: "Unknown command usersInfo."}},
		{name: "command not found by code only", err: mongo.CommandError{Code: 59, Message: "no such command: 'usersInfo'"}},
		{name: "atlas shared cluster", err: mongo.CommandError{Code: 8000, Name: "AtlasError", Message: "Unauthorized: not authorized"}},
		{name: "atlas dedicated cluster", err: mongo.CommandError{Code: 13, Name: "Unauthorized", Message: "not authorized on bytebase"}},
		{name: "another command error", err: mongo.CommandError{Code: 6, Name: "HostUnreachable", Message: "host unreachable"}, wantErr: true},
		{name: "not a command error", err: errors.New("connection reset by peer"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &Driver{client: usersInfoClient{err: tt.err}}
			roles, err := d.getInstanceRoles(context.Background())
			if tt.wantErr {
				require.ErrorContains(t, err, "cannot run usersInfo command")
				require.ErrorContains(t, err, tt.err.Error())
				return
			}
			require.NoError(t, err)
			require.Empty(t, roles)
		})
	}
}
