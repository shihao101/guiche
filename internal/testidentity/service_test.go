package testidentity

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type memoryIdentityRepository struct {
	id string
	input CreateInput
	ciphertext []byte
	keyVersion string
	credential HTTPAuthCredential
	disabled bool
}

func (r *memoryIdentityRepository) List(context.Context, string, string) ([]Identity, error) {
	return []Identity{}, nil
}

func (r *memoryIdentityRepository) Create(_ context.Context, _ string, id string, input CreateInput, keyVersion string, ciphertext []byte) (Identity, error) {
	r.id, r.input, r.keyVersion = id, input, keyVersion
	r.ciphertext = append([]byte(nil), ciphertext...)
	return Identity{
		ID:id, ProjectID:input.ProjectID, Name:input.Name, IdentityType:input.IdentityType,
		Username:input.Username, Roles:input.Roles, HTTPAuthScheme:input.HTTPAuthScheme,
		TargetOrigin:input.TargetOrigin, Notes:input.Notes,
		SecretConfigured:len(ciphertext)>0, Status:"ACTIVE",
	}, nil
}

func (r *memoryIdentityRepository) Disable(context.Context, string, string, string) error {
	r.disabled = true
	return nil
}

func (r *memoryIdentityRepository) ResolveHTTPAuth(context.Context, string, string, string) (HTTPAuthCredential, error) {
	return HTTPAuthCredential{
		Scheme:r.input.HTTPAuthScheme, Username:r.input.Username,
		Ciphertext:append([]byte(nil),r.ciphertext...), TargetOrigin:r.input.TargetOrigin,
	}, nil
}

func TestCreateEncryptsTestIdentityAndRuntimeResolverReturnsSecretOnlyToCaller(t *testing.T) {
	repository:=&memoryIdentityRepository{}
	service,err:=NewService(repository,make([]byte,32))
	if err!=nil { t.Fatalf("NewService: %v",err) }

	created,err:=service.Create(context.Background(),"operator",CreateInput{
		ProjectID:"project-id", EngagementID:"engagement-id", Name:"Readonly API",
		IdentityType:"TOKEN", Secret:"secret-value-that-must-not-leak",
		Roles:[]string{"readonly"}, HTTPAuthScheme:"BEARER",
		TargetOrigin:"HTTPS://API.Example.Test",
	})
	if err!=nil { t.Fatalf("Create: %v",err) }
	if !created.SecretConfigured || created.ID=="" { t.Fatalf("identity metadata missing: %#v",created) }
	if repository.input.Secret!="" { t.Fatal("plaintext credential was passed to repository") }
	if strings.Contains(string(repository.ciphertext),"secret-value-that-must-not-leak") {
		t.Fatal("ciphertext contains plaintext credential")
	}
	encoded,err:=json.Marshal(created)
	if err!=nil { t.Fatal(err) }
	if strings.Contains(string(encoded),"secret-value-that-must-not-leak") {
		t.Fatal("public identity metadata contains plaintext credential")
	}
	if created.TargetOrigin!="https://api.example.test" {
		t.Fatalf("origin was not normalized: %q",created.TargetOrigin)
	}

	scheme,username,secret,origin,err:=service.ResolveHTTPAuth(
		context.Background(),"project-id","engagement-id",created.ID,
	)
	if err!=nil { t.Fatalf("ResolveHTTPAuth: %v",err) }
	if scheme!="BEARER" || username!="" || secret!="secret-value-that-must-not-leak" ||
		origin!="https://api.example.test" {
		t.Fatalf("unexpected runtime credential projection: scheme=%q username=%q origin=%q",scheme,username,origin)
	}
}

func TestTestIdentityRejectsOriginCredentialsAndUnsupportedHTTPAuthPairings(t *testing.T) {
	service,err:=NewService(&memoryIdentityRepository{},make([]byte,32))
	if err!=nil { t.Fatalf("NewService: %v",err) }
	cases:=[]CreateInput{
		{ProjectID:"p",Name:"bad-origin",IdentityType:"TOKEN",Secret:"x",HTTPAuthScheme:"BEARER",TargetOrigin:"https://user:pass@example.test"},
		{ProjectID:"p",Name:"bad-scheme",IdentityType:"USERNAME_PASSWORD",Username:"tester",Secret:"x",HTTPAuthScheme:"BEARER",TargetOrigin:"https://example.test"},
		{ProjectID:"p",Name:"bad-secret",IdentityType:"TOKEN",HTTPAuthScheme:"BEARER",TargetOrigin:"https://example.test"},
		{ProjectID:"p",Name:"bad-query",IdentityType:"TOKEN",Secret:"x",HTTPAuthScheme:"BEARER",TargetOrigin:"https://example.test/?token=x"},
	}
	for _,input:=range cases {
		if _,err:=service.Create(context.Background(),"operator",input); err==nil {
			t.Errorf("unsafe or incomplete test identity accepted: %#v",input)
		}
	}
}
