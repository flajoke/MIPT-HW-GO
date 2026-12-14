package rpc

import (
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/auth"
	"context"
)

type Auth struct {
	pb.UnimplementedAuthServiceServer
	Service *auth.Service
}

func (s *Auth) Register(ctx context.Context, in *pb.Credentials) (*pb.User, error) {
	u, e := s.Service.Register(ctx, in.Email, in.Password)
	if e != nil {
		return nil, Error(e)
	}
	return &pb.User{Id: u.ID, Email: u.Email}, nil
}
func (s *Auth) Login(ctx context.Context, in *pb.Credentials) (*pb.Token, error) {
	raw, seconds, e := s.Service.Login(ctx, in.Email, in.Password)
	if e != nil {
		return nil, Error(e)
	}
	return &pb.Token{AccessToken: raw, TokenType: "Bearer", ExpiresIn: seconds}, nil
}
