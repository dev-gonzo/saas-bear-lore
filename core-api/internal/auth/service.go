package auth

import (
	"context"
	"fmt"
	"github.com/coreos/go-oidc/v3/oidc"
	"strings"
)

type ServiceVerifier struct {
	verifier *oidc.IDTokenVerifier
	azps     map[string]struct{}
}

func NewServiceVerifier(ctx context.Context, internal, external, azp string) *ServiceVerifier {
	keys := oidc.NewRemoteKeySet(ctx, strings.TrimRight(internal, "/")+"/protocol/openid-connect/certs")
	allowed := make(map[string]struct{})
	for _, item := range strings.Split(azp, ",") {
		if item = strings.TrimSpace(item); item != "" {
			allowed[item] = struct{}{}
		}
	}
	return &ServiceVerifier{oidc.NewVerifier(external, keys, &oidc.Config{SkipClientIDCheck: true}), allowed}
}
func (v *ServiceVerifier) Verify(ctx context.Context, header string) error {
	if !strings.HasPrefix(header, "Bearer ") {
		return fmt.Errorf("missing service credential")
	}
	token, err := v.verifier.Verify(ctx, strings.TrimPrefix(header, "Bearer "))
	if err != nil {
		return err
	}
	var c struct {
		AZP string `json:"azp"`
	}
	if err := token.Claims(&c); err != nil {
		return fmt.Errorf("invalid service identity")
	}
	if _, ok := v.azps[c.AZP]; !ok {
		return fmt.Errorf("invalid service identity")
	}
	return nil
}
