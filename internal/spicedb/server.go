package spicedb

import (
	"context"
	"fmt"
	"time"

	pb "github.com/authzed/authzed-go/proto/authzed/api/v1"
	authzed "github.com/authzed/authzed-go/v1"
	datastorecfg "github.com/authzed/spicedb/pkg/cmd/datastore"
	"github.com/authzed/spicedb/pkg/cmd/server"
	"github.com/authzed/spicedb/pkg/cmd/util"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"

	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/schema"
)

// Server manages an embedded in-memory SpiceDB instance.
type Server struct {
	cancel context.CancelFunc
	conn   *grpc.ClientConn
	Client *authzed.Client
}

// StartServer launches an embedded SpiceDB server with an in-memory datastore
// using a buffered in-process connection, and returns a connected Server.
func StartServer(ctx context.Context) (*Server, error) {
	// Suppress SpiceDB's internal trace/debug logging.
	zerolog.SetGlobalLevel(zerolog.WarnLevel)

	cfg := server.NewConfigWithOptionsAndDefaults(
		server.WithGRPCServer(util.GRPCServerConfig{
			Network:    util.BufferedNetwork,
			BufferSize: 1024 * 1024,
			Enabled:    true,
		}),
		server.WithHTTPGateway(util.HTTPServerConfig{HTTPEnabled: false}),
		server.WithMetricsAPI(util.HTTPServerConfig{HTTPEnabled: false}),
		server.WithDatastoreConfig(datastorecfg.Config{
			Engine: "memory",
		}),
		server.WithPresharedSecureKey("spicebox-local"),
		server.WithTelemetryEndpoint(""),
		server.WithDispatchServer(util.GRPCServerConfig{Enabled: false}),
	)

	ctx, cancel := context.WithCancel(ctx)

	srv, err := cfg.Complete(ctx)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("complete spicedb config: %w", err)
	}

	go func() {
		_ = srv.Run(ctx)
	}()

	// Poll for readiness instead of sleeping a fixed 500ms.
	// The buffered in-process connection becomes available quickly.
	var conn *grpc.ClientConn
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err = srv.GRPCDialContext(ctx)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			return nil, fmt.Errorf("spicedb: timed out waiting for server readiness: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	client := &authzed.Client{
		SchemaServiceClient:      pb.NewSchemaServiceClient(conn),
		PermissionsServiceClient: pb.NewPermissionsServiceClient(conn),
		WatchServiceClient:       pb.NewWatchServiceClient(conn),
	}

	// Write the predefined schema.
	_, err = client.WriteSchema(ctx, &pb.WriteSchemaRequest{Schema: schema.Schema})
	if err != nil {
		_ = conn.Close()
		cancel()
		return nil, fmt.Errorf("write schema: %w", err)
	}

	return &Server{
		cancel: cancel,
		conn:   conn,
		Client: client,
	}, nil
}

// Stop shuts down the embedded SpiceDB server and closes the gRPC connection.
func (s *Server) Stop() {
	if s.conn != nil {
		if err := s.conn.Close(); err != nil {
			debuglog.Printf("spicedb: failed to close connection: %v", err)
		}
	}
	if s.cancel != nil {
		s.cancel()
	}
}
