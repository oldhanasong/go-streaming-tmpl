package callback

import (
	"context"
	"fmt"
)

func OnServerStarted(_ context.Context) error {
	printServerStarted()
	return nil
}

func printServerStarted() {
	fmt.Println("Server is up and running")
}
