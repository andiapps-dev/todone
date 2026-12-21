// genvapid prints a fresh VAPID keypair (the identity the server uses to sign
// Web Push messages) in the form to paste into your secrets store. Run it ONCE: every
// device's push subscription is bound to the public key, so regenerating it
// orphans all of them.
package main

import (
	"fmt"
	"os"

	webpush "github.com/SherClockHolmes/webpush-go"
)

func main() {
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n", pub, priv)
}
