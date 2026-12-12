package auth

import "context"

type ServiceVerifier struct{}

func NewServiceVerifier(_ context.Context, _, _, _ string) *ServiceVerifier {
	return &ServiceVerifier{}
}

func (v *ServiceVerifier) Verify(_ context.Context, _ string) error {
	return nil
}
