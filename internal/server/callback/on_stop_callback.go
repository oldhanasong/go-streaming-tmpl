package callback

import (
	"context"
	"fmt"
)

func OnServerStopped(_ context.Context) error {
	printServerStopped()
	return nil
}

func printServerStopped() {
	fmt.Println("Server shutdown")
}
