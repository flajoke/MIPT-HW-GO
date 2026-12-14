// probe provides healthchecks inside the minimal runtime image.
package main

import (
	"context"
	"fmt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"net/http"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 3 {
		os.Exit(1)
	}
	ctx, c := context.WithTimeout(context.Background(), 2*time.Second)
	defer c()
	var e error
	switch os.Args[1] {
	case "http":
		var r *http.Response
		r, e = (&http.Client{Timeout: 2 * time.Second}).Get(os.Args[2])
		if e == nil {
			r.Body.Close()
			if r.StatusCode != 200 {
				e = fmt.Errorf("status %d", r.StatusCode)
			}
		}
	case "grpc":
		var conn *grpc.ClientConn
		conn, e = grpc.NewClient(os.Args[2], grpc.WithTransportCredentials(insecure.NewCredentials()))
		if e == nil {
			defer conn.Close()
			var r *pb.HealthCheckResponse
			r, e = pb.NewHealthClient(conn).Check(ctx, &pb.HealthCheckRequest{})
			if e == nil && r.Status != pb.HealthCheckResponse_SERVING {
				e = fmt.Errorf("not serving")
			}
		}
	default:
		os.Exit(1)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
