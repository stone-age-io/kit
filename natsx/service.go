package natsx

import (
	"errors"
	"fmt"
	"maps"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/micro"

	"github.com/stone-age-io/kit/version"
)

// Service describes a process for NATS service discovery.
type Service struct {
	// Name is the program's discovery name. Every instance of a program shares
	// it, which is what lets one $SRV.PING.<name> find all of them.
	Name        string
	Description string
	// Code is the code of this instance's Thing. It goes into the metadata as
	// "code", the key the console joins a running service to its Thing on
	// (ADR 0008 rule 4). Required.
	Code string
	// Metadata is added to the service's metadata. "code" and "version" are
	// set by RegisterService and win over the same keys here.
	Metadata map[string]string
}

// RegisterService announces this process on the NATS micro discovery protocol,
// so `nats micro ls` shows what runs, at which version, and on which Thing.
// The service has no endpoints: $SRV.PING, $SRV.INFO and $SRV.STATS answer with
// identity, and there is nothing to call through it. Add endpoints to the
// returned service if the program has any.
//
// It works before the connection has landed: micro's subscriptions wait in the
// client. Stop the returned service before closing the connection.
func RegisterService(nc *nats.Conn, s Service) (micro.Service, error) {
	if s.Code == "" {
		return nil, errors.New("natsx: a service needs its Thing code (ADR 0008 rule 4)")
	}
	meta := make(map[string]string, len(s.Metadata)+2)
	maps.Copy(meta, s.Metadata)
	build := version.Build()
	meta["code"] = s.Code
	meta["version"] = build

	svc, err := micro.AddService(nc, micro.Config{
		Name:        s.Name,
		Version:     version.Semver(build),
		Description: s.Description,
		Metadata:    meta,
	})
	if err != nil {
		return nil, fmt.Errorf("natsx: register service %q: %w", s.Name, err)
	}
	return svc, nil
}
