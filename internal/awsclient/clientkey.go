package awsclient

import (
	"fmt"
	"reflect"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// ClientKey identifies the (credentials provider, region) pair a memoized AWS
// client was built for, so an accessor can detect when the session has moved
// on and a rebuild is due. The creds provider identity changes whenever a
// fresh CredentialsProvider is installed, so comparing the interface value
// detects a role switch; region is compared directly.
type ClientKey struct {
	creds  credentialProviderKey
	region string
}

type credentialProviderKey struct {
	typ  reflect.Type
	ptr  uintptr
	repr string
}

func NewClientKey(creds aws.CredentialsProvider, region string) ClientKey {
	return ClientKey{creds: newCredentialProviderKey(creds), region: region}
}

// NewCredentialProviderKey identifies a CredentialsProvider value for
// memoization comparisons (pointer identity where possible, formatted value
// otherwise).
func NewCredentialProviderKey(creds aws.CredentialsProvider) CredentialProviderKey {
	return newCredentialProviderKey(creds)
}

// CredentialProviderKey is the exported alias of the provider identity key.
type CredentialProviderKey = credentialProviderKey

func newCredentialProviderKey(creds aws.CredentialsProvider) credentialProviderKey {
	if creds == nil {
		return credentialProviderKey{}
	}
	v := reflect.ValueOf(creds)
	t := v.Type()
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice, reflect.UnsafePointer:
		return credentialProviderKey{typ: t, ptr: v.Pointer()}
	default:
		return credentialProviderKey{typ: t, repr: fmt.Sprintf("%#v", creds)}
	}
}
