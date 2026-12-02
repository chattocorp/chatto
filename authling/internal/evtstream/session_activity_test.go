package evtstream

import (
	"testing"

	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestSessionActivityEventValidation(t *testing.T) {
	signedIn := func(accountID string, method corev1.SignInMethod) *corev1.Event {
		return &corev1.Event{Id: "evt_signin", CreatedAt: timestamppb.Now(), Event: &corev1.Event_SignedIn{SignedIn: &corev1.SignedInEvent{AccountId: accountID, Method: method}}}
	}
	signedOut := func(accountID string) *corev1.Event {
		return &corev1.Event{Id: "evt_signout", CreatedAt: timestamppb.Now(), Event: &corev1.Event_SignedOut{SignedOut: &corev1.SignedOutEvent{AccountId: accountID}}}
	}
	for _, id := range []string{"", "email@example.invalid", "acc.*", "acc/other"} {
		if validate(signedIn(id, corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD)) == nil || validate(signedOut(id)) == nil {
			t.Fatalf("accepted session activity for account ID %q", id)
		}
	}
	for _, method := range []corev1.SignInMethod{corev1.SignInMethod_SIGN_IN_METHOD_UNSPECIFIED, corev1.SignInMethod(99)} {
		if validate(signedIn("acc_valid", method)) == nil {
			t.Fatalf("accepted sign-in method %v", method)
		}
	}
	for _, e := range []*corev1.Event{
		signedIn("acc_valid", corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD),
		signedIn("acc_valid", corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD_RESET),
		signedOut("acc_valid"),
	} {
		if err := validate(e); err != nil {
			t.Fatal(err)
		}
		// The erasure projection must see these events on their account.
		if EventAccountID(e) != "acc_valid" {
			t.Fatal("session activity is missing from the erasure boundary")
		}
	}
}
