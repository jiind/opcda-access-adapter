package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	opcdav1 "github.com/jiind/opcda-access-adapter/api/opcda/v1"
	"github.com/jiind/opcda-access-adapter/internal/opcda"
	"github.com/jiind/opcda-access-adapter/internal/validation/fixture"
	"google.golang.org/grpc/codes"
)

func validateOptionalInterfaces(ctx context.Context, client opcdav1.OPCDAAccessClient, clsid string, profile fixture.OptionalInterfaceProfile) error {
	status, err := waitConnected(ctx, client, 1)
	if err != nil {
		return err
	}
	if status.Source == nil || !strings.EqualFold(status.Source.Clsid, clsid) || !status.WriteEnabled {
		return fmt.Errorf("unexpected source or Write mode in optional-interface fixture")
	}
	discovery := "supported"
	if profile == fixture.NoBrowseProperties {
		discovery = "unsupported"
	}
	callbacks := profile != fixture.NoCallbacks
	capabilities := status.Capabilities
	if capabilities == nil || capabilities.Browse != discovery || capabilities.Properties != discovery ||
		capabilities.Subscribe != callbacks || !capabilities.Read || !capabilities.Write {
		return fmt.Errorf("gRPC Status did not report the fixture's available DA interfaces")
	}

	browse, browseErr := client.Browse(ctx, &opcdav1.DABrowseRequest{Path: []string{"Test"}})
	if profile == fixture.NoBrowseProperties {
		if !hasDAError(browseErr, codes.Unimplemented, string(opcda.CodeBrowseUnsupported)) {
			return fmt.Errorf("gRPC Browse did not return BROWSE_UNSUPPORTED")
		}
		_, err = client.AvailableItemProperties(ctx, &opcdav1.DAAvailableItemPropertiesRequest{ItemId: fixtureFloatItem})
		if !hasDAError(err, codes.Unimplemented, string(opcda.CodePropertiesUnsupported)) {
			return fmt.Errorf("gRPC property discovery did not return PROPERTIES_UNSUPPORTED")
		}
		_, err = client.ItemProperties(ctx, &opcdav1.DAItemPropertiesRequest{ItemId: fixtureFloatItem, PropertyIds: []uint32{5}})
		if !hasDAError(err, codes.Unimplemented, string(opcda.CodePropertiesUnsupported)) {
			return fmt.Errorf("gRPC property Read did not return PROPERTIES_UNSUPPORTED")
		}
	} else {
		if browseErr != nil || len(browse.GetEntries()) == 0 {
			return fmt.Errorf("gRPC Browse failed on the synchronous fixture")
		}
		if err := validateItemProperties(ctx, client); err != nil {
			return err
		}
	}

	original, err := readFixtureFloat(ctx, client)
	if err != nil {
		return err
	}
	if callbacks {
		if err := validateSubscribeStream(ctx, client, original); err != nil {
			return err
		}
	} else {
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		stream, err := client.Subscribe(callCtx, &opcdav1.DASubscribeRequest{
			Items: []*opcdav1.DASubscribeItem{{ItemId: fixtureFloatItem}}, RequestedUpdateRateMs: 250,
		})
		if err == nil {
			_, err = stream.Recv()
		}
		if !hasDAError(err, codes.Unimplemented, string(opcda.CodeSubscribeUnsupported)) {
			return fmt.Errorf("gRPC Subscribe did not return SUBSCRIBE_UNSUPPORTED")
		}
		if err := restoreFixtureFloat(ctx, client, original); err != nil {
			return err
		}
	}
	after, err := waitConnected(ctx, client, status.Source.ConnectionGeneration)
	if err != nil {
		return err
	}
	if after.GetSource().GetConnectionGeneration() != status.Source.ConnectionGeneration ||
		after.Runtime == nil || after.Runtime.SubscriptionCount != 0 {
		return fmt.Errorf("gRPC optional-interface scenario changed the connection or left a DA group")
	}
	fmt.Printf("GRPC_REAL_DA_OPTIONAL_INTERFACES_PASS profile=%s read=true write=true callbacks=%t valuesLogged=false\n", profile, callbacks)
	return nil
}
