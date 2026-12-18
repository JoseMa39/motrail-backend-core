package mongodb

import (
	"context"
	"time"

	identity "github.com/JoseMa39/motrail-backend-core/internal/usecases/identity"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type Tokens struct{ Store }

func (t Tokens) PutTicket(ctx context.Context, id string, ticket identity.Ticket) error {
	_, err := t.DB.Collection("authTickets").InsertOne(ctx, bson.M{"_id": id, "kind": ticket.Kind, "email": ticket.Email, "nonce": ticket.Nonce, "verifier": ticket.Verifier, "returnto": ticket.ReturnTo, "expiresat": ticket.ExpiresAt})
	return translate(err)
}
func (t Tokens) TakeTicket(ctx context.Context, id, kind string, now time.Time) (ticket identity.Ticket, err error) {
	err = translate(t.DB.Collection("authTickets").FindOneAndDelete(ctx, bson.M{"_id": id, "kind": kind, "expiresat": bson.M{"$gt": now}}).Decode(&ticket))
	return
}
func (t Tokens) PutSession(ctx context.Context, id string, session identity.Session) error {
	_, err := t.DB.Collection("authSessions").InsertOne(ctx, bson.M{"_id": id, "userid": session.UserID, "credentialversion": session.CredentialVersion, "expiresat": session.ExpiresAt})
	return translate(err)
}
func (t Tokens) Session(ctx context.Context, id string, now time.Time) (session identity.Session, err error) {
	err = translate(t.DB.Collection("authSessions").FindOne(ctx, bson.M{"_id": id, "expiresat": bson.M{"$gt": now}}).Decode(&session))
	return
}
func (t Tokens) DeleteSession(ctx context.Context, id string) error {
	_, err := t.DB.Collection("authSessions").DeleteOne(ctx, bson.M{"_id": id})
	return err
}
