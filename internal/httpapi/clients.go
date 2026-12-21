package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/aurimasniekis/go-x/humakit"

	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
)

// TokenCreated is a new token, shown once.
type TokenCreated struct {
	Token  string        `json:"token" doc:"Bearer token; shown only now"`
	Record clients.Token `json:"record"`
}

// AddClients declares MCP client administration. Clients never reach this
// API: their tokens only open /mcp and /agent/v1.
func AddClients(ops *Operations, svc *clients.Service) {
	read, manage, tags := Can(identity.ClientsRead), Can(identity.ClientsManage), []string{"MCP clients"}
	Add(ops, huma.Operation{OperationID: "list-mcp-tools", Method: http.MethodGet, Path: "/mcp-tools", Summary: "List the MCP tools clients may be limited to", Tags: tags}, read,
		func(context.Context, *struct{}) (*List[string], error) {
			return listOf(append([]string(nil), svc.Tools...)), nil
		})
	Add(ops, huma.Operation{OperationID: "list-mcp-clients", Method: http.MethodGet, Path: "/mcp-clients", Summary: "List MCP clients", Tags: tags}, read,
		func(ctx context.Context, _ *struct{}) (*List[clients.Client], error) {
			items, err := svc.List(ctx)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "get-mcp-client", Method: http.MethodGet, Path: "/mcp-clients/{id}", Summary: "Get an MCP client", Tags: tags}, read,
		func(ctx context.Context, in *ByID) (*Versioned[clients.Client], error) {
			return versioned(svc.Get(ctx, in.ID))
		})
	Add(ops, huma.Operation{OperationID: "create-mcp-client", Method: http.MethodPost, Path: "/mcp-clients", Summary: "Add an MCP client and issue its first token",
		Tags: tags, DefaultStatus: http.StatusCreated}, manage,
		func(ctx context.Context, in *struct{ Body clients.Input }) (*struct{ Body clients.Created }, error) {
			c, err := svc.Create(ctx, in.Body)
			if err == nil {
				tag(&c.Client)
			}
			return &struct{ Body clients.Created }{c}, err
		})
	Add(ops, huma.Operation{OperationID: "update-mcp-client", Method: http.MethodPut, Path: "/mcp-clients/{id}", Summary: "Change an MCP client", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ByID
			humakit.IfMatchInput
			Body clients.Input
		}) (*Versioned[clients.Client], error) {
			return versioned(svc.Update(ctx, in.ID, in.Body, matches[clients.Client](in.IfMatchInput)))
		})
	Add(ops, huma.Operation{OperationID: "delete-mcp-client", Method: http.MethodDelete, Path: "/mcp-clients/{id}", Summary: "Remove an MCP client and revoke its tokens", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{}, error) { return nil, svc.Delete(ctx, in.ID) })
	Add(ops, huma.Operation{OperationID: "issue-mcp-token", Method: http.MethodPost, Path: "/mcp-clients/{id}/tokens", Summary: "Issue another token",
		Tags: tags, DefaultStatus: http.StatusCreated}, manage,
		func(ctx context.Context, in *struct {
			ByID
			Body struct {
				Name    string `json:"name,omitempty" maxLength:"100"`
				TTLDays int    `json:"ttl_days,omitempty" minimum:"0" maximum:"3650" doc:"0: never expires"`
			}
		}) (*struct{ Body TokenCreated }, error) {
			raw, rec, err := svc.IssueToken(ctx, in.ID, in.Body.Name, time.Duration(in.Body.TTLDays)*24*time.Hour)
			return &struct{ Body TokenCreated }{TokenCreated{Token: raw, Record: rec}}, err
		})
	Add(ops, huma.Operation{OperationID: "update-mcp-token", Method: http.MethodPatch, Path: "/mcp-clients/{id}/tokens/{token}", Summary: "Rename a token or change its expiry", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ID    string `path:"id"`
			Token string `path:"token"`
			Body  clients.TokenChange
		}) (*struct{ Body clients.Token }, error) {
			t, err := svc.UpdateToken(ctx, in.ID, in.Token, in.Body)
			return &struct{ Body clients.Token }{t}, err
		})
	Add(ops, huma.Operation{OperationID: "revoke-mcp-token", Method: http.MethodDelete, Path: "/mcp-clients/{id}/tokens/{token}", Summary: "Revoke a token", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ID    string `path:"id"`
			Token string `path:"token"`
		}) (*struct{}, error) {
			return nil, svc.RevokeToken(ctx, in.ID, in.Token)
		})
	Add(ops, huma.Operation{OperationID: "list-mcp-requests", Method: http.MethodGet, Path: "/mcp-requests", Summary: "List recent tool calls (without arguments)", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Client string `query:"client"`
			Limit  int    `query:"limit" minimum:"1" maximum:"1000" default:"200"`
		}) (*List[clients.Request], error) {
			id := ""
			if in.Client != "" {
				c, err := svc.Get(ctx, in.Client)
				if err != nil {
					return nil, err
				}
				id = c.ID
			}
			items, err := svc.Requests(ctx, id, max(in.Limit, 1))
			return listOf(items), err
		})
}
