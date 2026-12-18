package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	domain "github.com/JoseMa39/motrail-backend-core/internal/domain/identity"
	persistence "github.com/JoseMa39/motrail-backend-core/internal/infrastructure/persistence/mongodb"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/access"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/identity"
	"github.com/JoseMa39/motrail-backend-core/internal/usecases/organizations"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type fakeMail struct{ link, invitation string }

func (m *fakeMail) SendInvitation(_ context.Context, _, link string) error {
	m.invitation = link
	return nil
}

func (m *fakeMail) SendRegistration(_ context.Context, _, link string) error {
	m.link = link
	return nil
}

type fakeGoogle struct{ nonce, verifier string }

func (g *fakeGoogle) URL(state, nonce, verifier string) string {
	g.nonce, g.verifier = nonce, verifier
	return "https://example.test/authorize?state=" + state
}
func (g *fakeGoogle) Exchange(_ context.Context, code, nonce, verifier string) (domain.Principal, error) {
	if code != "fixture-code" || g.nonce != nonce || g.verifier != verifier {
		return domain.Principal{}, fmt.Errorf("invalid Google fixture")
	}
	return domain.Principal{UserID: "google:fixture", VerifiedEmail: "google@example.test"}, nil
}

func TestAuthWithMongoDB(t *testing.T) {
	uri := os.Getenv("MOTRAIL_TEST_MONGODB_URI")
	if uri == "" {
		t.Skip("set MOTRAIL_TEST_MONGODB_URI for integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database(fmt.Sprintf("motrail_http_test_%d", time.Now().UnixNano()))
	defer db.Drop(ctx)
	if err = persistence.ApplySchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := persistence.Store{DB: db}
	scope := access.Scope{Store: store}
	sender, google := &fakeMail{}, &fakeGoogle{}
	router := NewRouter(nil)
	const origin = "https://motrail.example.test"
	auth := identity.Authentication{Accounts: identity.Service{Scope: scope}, Tokens: persistence.Tokens{Store: store}}
	AuthRoutes{Auth: auth,
		Organizations: organizations.Service{Scope: scope}, Origin: origin, Mail: sender, Google: google, InvitationMail: sender}.Register(router)

	requestCount := 0
	call := func(method, path, data, requestOrigin string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(data))
		requestCount++
		request.RemoteAddr = fmt.Sprintf("192.0.2.%d:12345", requestCount)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", requestOrigin)
		if cookie != nil {
			request.AddCookie(cookie)
		}
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, request)
		if reply.Code != status {
			t.Fatalf("%s %s: got %d, want %d (%s)", method, path, reply.Code, status, reply.Body.String())
		}
		return reply
	}
	call("POST", "/v1/auth/register", `{"email":"new@example.test"}`, "https://other.example.test", nil, 403)
	call("POST", "/v1/auth/register", `{"email":"new@example.test"}`, origin, nil, 202)
	link, err := url.Parse(sender.link)
	if err != nil {
		t.Fatal(err)
	}
	if link.Path != "/register/complete" {
		t.Fatalf("unexpected verification route %s", link.Path)
	}
	body, _ := json.Marshal(map[string]string{"token": strings.TrimPrefix(link.Fragment, "token="), "password": "long synthetic password"})
	signup := call("POST", "/v1/auth/register/complete", string(body), origin, nil, 204)
	cookie := signup.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatal("session cookie is missing attributes")
	}
	call("POST", "/v1/auth/register/complete", string(body), origin, nil, 400)
	call("POST", "/v1/auth/login", `{"email":"new@example.test","password":"wrong password"}`, origin, nil, 401)
	login := call("POST", "/v1/auth/login", `{"email":"new@example.test","password":"long synthetic password"}`, origin, nil, 204)
	session := login.Result().Cookies()[0]
	organization := `{"name":"Synthetic workshop","requestId":"c6b7cd8d-b46e-4331-b125-b06442183165"}`
	call("POST", "/v1/organizations", organization, origin, nil, 401)
	call("POST", "/v1/organizations", organization, origin, session, 201)
	call("POST", "/v1/organizations", organization, origin, session, 201)
	profile := call("GET", "/v1/auth/session", "", origin, session, 200)
	if strings.Count(profile.Body.String(), "Synthetic workshop") != 1 {
		t.Fatal(profile.Body.String())
	}
	call("POST", "/v1/auth/logout", "{}", origin, session, 204)
	call("GET", "/v1/auth/session", "", origin, session, 401)
	redirect := call("GET", "/v1/auth/google", "", origin, nil, 303)
	authURL, err := url.Parse(redirect.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	oauth := redirect.Result().Cookies()[0]
	bad := call("GET", "/v1/auth/google/callback?state=wrong&code=fixture-code", "", origin, oauth, 303)
	if !strings.HasSuffix(bad.Header().Get("Location"), "/login?error=google") {
		t.Fatal("mismatched state accepted")
	}
	callback := "/v1/auth/google/callback?code=fixture-code&state=" + authURL.Query().Get("state")
	success := call("GET", callback, "", origin, oauth, 303)
	if !strings.HasSuffix(success.Header().Get("Location"), "/onboarding") {
		t.Fatal("Google fixture did not authenticate")
	}
	replay := call("GET", callback, "", origin, oauth, 303)
	if !strings.HasSuffix(replay.Header().Get("Location"), "/login?error=google") {
		t.Fatal("OAuth ticket replay accepted")
	}
	call("GET", "/v1/auth/session", "", origin, success.Result().Cookies()[1], 200)
	// Verify a separately authenticated account can join through an emailed invitation.
	ownerLogin := call("POST", "/v1/auth/login", `{"email":"new@example.test","password":"long synthetic password"}`, origin, nil, 204)
	ownerCookie := ownerLogin.Result().Cookies()[0]
	var sessionData struct{ Organizations []struct{ ID string } }
	if err := json.Unmarshal(profile.Body.Bytes(), &sessionData); err != nil {
		t.Fatal(err)
	}
	orgID := sessionData.Organizations[0].ID
	orgPath := "/v1/organizations/" + orgID
	googleCookie := success.Result().Cookies()[1]
	workshopRoute := orgPath + "/workshops"
	workshop := `{"name":"Synthetic first workshop","requestId":"c6b7cd8d-b46e-4331-b125-b06442183167"}`
	call("POST", workshopRoute, workshop, origin, nil, 401)
	call("POST", workshopRoute, workshop, origin, googleCookie, 400)
	call("POST", workshopRoute, workshop, "https://other.example.test", ownerCookie, 403)
	call("POST", workshopRoute, workshop, origin, ownerCookie, 201)
	call("POST", workshopRoute, workshop, origin, ownerCookie, 201)
	listed := call("GET", workshopRoute, "", origin, ownerCookie, 200)
	if strings.Count(listed.Body.String(), "Synthetic first workshop") != 1 {
		t.Fatal(listed.Body.String())
	}
	call("GET", workshopRoute, "", origin, googleCookie, 404)
	call("GET", orgPath+"/team", "", origin, nil, 401)
	call("GET", orgPath+"/team", "", origin, googleCookie, 400)
	team := call("GET", orgPath+"/team", "", origin, ownerCookie, 200)
	if !strings.Contains(team.Body.String(), `"organizationRole":"owner"`) ||
		!strings.Contains(team.Body.String(), `"name":"new@example.test"`) {
		t.Fatal(team.Body.String())
	}
	var workshopsPage struct{ Items []struct{ ID string } }
	if err := json.Unmarshal(listed.Body.Bytes(), &workshopsPage); err != nil || len(workshopsPage.Items) != 1 {
		t.Fatalf("unexpected workshops: %s (%v)", listed.Body.String(), err)
	}
	scopedTeam := workshopRoute + "/" + workshopsPage.Items[0].ID + "/team"
	call("GET", scopedTeam, "", origin, ownerCookie, 200)
	call("POST", scopedTeam+"/outside", `{"role":"manager","active":true,"requestId":"c6b7cd8d-b46e-4331-b125-b06442183168"}`, origin, googleCookie, 400)

	payload := `{"email":"google@example.test","role":"admin","requestId":"c6b7cd8d-b46e-4331-b125-b06442183166"}`
	call("POST", orgPath+"/invitations", payload, origin, googleCookie, 400)
	invitation := call("POST", orgPath+"/invitations", payload, origin, ownerCookie, 201)
	var result struct {
		ID        string
		ExpiresAt time.Time
	}
	if err := json.Unmarshal(invitation.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if until := time.Until(result.ExpiresAt); until < 6*24*time.Hour || until > 7*24*time.Hour {
		t.Fatalf("incorrect expiry: %s", until)
	}
	route := orgPath + "/invitations/" + result.ID
	link, _ = url.Parse(sender.invitation)
	if continuation := invitationContinuation(link.RequestURI()); continuation == "" {
		t.Fatal("invitation link cannot be resumed")
	}
	call("GET", route, "", origin, ownerCookie, 404)
	call("GET", route, "", origin, googleCookie, 200)
	call("POST", route+"/accept", "{}", origin, googleCookie, 200)
	call("POST", route+"/accept", "{}", origin, googleCookie, 200)
	joined := call("GET", "/v1/auth/session", "", origin, googleCookie, 200)
	if !strings.Contains(joined.Body.String(), orgID) {
		t.Fatal("membership not granted")
	}

	account := "/v1/account/profile"
	call("GET", account, "", origin, nil, 401)
	call("POST", account, `{"email":"forged@example.test"}`, origin, ownerCookie, 400)
	call("POST", account, `{"birthDate":"2999-01-01"}`, origin, ownerCookie, 400)
	call("POST", account, `{"birthDate":"2000-02-31"}`, origin, ownerCookie, 400)
	call("POST", account, `{"name":"Sample Owner","phone":"12345","birthDate":"1990-03-19"}`, origin, ownerCookie, 204)
	personal := call("GET", account, "", origin, ownerCookie, 200)
	if !strings.Contains(personal.Body.String(), "1990-03-19") || !strings.Contains(personal.Body.String(), "Sample Owner") {
		t.Fatal(personal.Body.String())
	}
	directory := call("GET", orgPath+"/team", "", origin, ownerCookie, 200)
	if strings.Contains(directory.Body.String(), "1990-03-19") {
		t.Fatal("private date returned in team directory")
	}
	call("POST", account, `{"phone":"","birthDate":""}`, origin, ownerCookie, 204)
	cleared := call("GET", account, "", origin, ownerCookie, 200)
	if !strings.Contains(cleared.Body.String(), `"birthDate":""`) || !strings.Contains(cleared.Body.String(), "Sample Owner") {
		t.Fatal(cleared.Body.String())
	}

	workshopID := workshopsPage.Items[0].ID
	shopDetails := workshopRoute + "/" + workshopID + "/details"
	orgDetails := orgPath + "/details"
	otherScope := "/v1/organizations/outside/workshops/" + workshopID + "/details"
	call("GET", otherScope, "", origin, ownerCookie, 400)
	update := `{"requestId":"c6b7cd8d-b46e-4331-b125-b06442183169","profile":{"municipality":"Pinto","address":"Example 1"}}`
	call("POST", shopDetails, update, origin, ownerCookie, 204)
	persisted := call("GET", shopDetails, "", origin, ownerCookie, 200)
	if !strings.Contains(persisted.Body.String(), "Pinto") || !strings.Contains(persisted.Body.String(), "Synthetic first workshop") {
		t.Fatal(persisted.Body.String())
	}
	call("POST", orgDetails, `{"requestId":"c6b7cd8d-b46e-4331-b125-b06442183170","profile":{"legalName":"Denied"}}`, origin, ownerCookie, 400)
	for _, role := range []domain.Role{domain.Viewer, domain.Manager} {
		user := domain.User{ID: "test:" + string(role), Email: string(role) + "@example.test", Verified: true, Organizations: []domain.Membership{
			{OrganizationID: orgID, Role: domain.Member, Active: true, Workshops: []domain.Assignment{{WorkshopID: workshopID, Role: role, Active: true}}},
		}}
		if err := store.Write(ctx, func(tx access.Transaction) error { return tx.SaveUser(user) }); err != nil {
			t.Fatal(err)
		}
		token, err := auth.StartSession(ctx, domain.Principal{UserID: user.ID})
		if err != nil {
			t.Fatal(err)
		}
		cookie := &http.Cookie{Name: sessionCookie, Value: token}
		call("GET", shopDetails, "", origin, cookie, 200)
		expected := 403
		if role == domain.Manager {
			expected = 204
		}
		patch := `{"requestId":"c6b7cd8d-b46e-4331-b125-b06442183171","profile":{"address":""}}`
		call("POST", shopDetails, patch, origin, cookie, expected)
		call("POST", orgDetails, strings.Replace(patch, "83171", "83172", 1), origin, cookie, 403)
		call("POST", otherScope, strings.Replace(patch, "83171", "83173", 1), origin, cookie, 400)
	}
	shop := call("GET", shopDetails, "", origin, ownerCookie, 200)
	if !strings.Contains(shop.Body.String(), `"address":""`) || !strings.Contains(shop.Body.String(), "Pinto") {
		t.Fatal(shop.Body.String())
	}

	password := "/v1/account/password"
	payload = `{"currentPassword":"long synthetic password","newPassword":"another synthetic password"}`
	call("POST", password, payload, origin, googleCookie, 403)
	call("POST", password, `{"currentPassword":"wrong","newPassword":"another synthetic password"}`, origin, ownerCookie, 403)
	otherSession := call("POST", "/v1/auth/login", `{"email":"new@example.test","password":"long synthetic password"}`, origin, nil, 204).Result().Cookies()[0]
	rotated := call("POST", password, payload, origin, ownerCookie, 204).Result().Cookies()[0]
	if rotated.Value == ownerCookie.Value {
		t.Fatal("session token not rotated")
	}
	call("GET", account, "", origin, rotated, 200)
	call("GET", account, "", origin, ownerCookie, 401)
	call("GET", account, "", origin, otherSession, 401)
	call("POST", "/v1/auth/login", `{"email":"new@example.test","password":"long synthetic password"}`, origin, nil, 401)
	call("POST", "/v1/auth/login", `{"email":"new@example.test","password":"another synthetic password"}`, origin, nil, 204)

}
