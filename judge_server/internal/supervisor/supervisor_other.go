//go:build !linux

package supervisor

import "fmt"

func Run(options Options) error {
	return fmt.Errorf("trusted supervisor requires Linux")
}
