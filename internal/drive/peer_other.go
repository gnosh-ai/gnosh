//go:build !linux && !darwin

package drive

import "errors"

// socketPeer cannot tell who connected here: no link is taken.
func socketPeer(fd int) (int, error) {
	return 0, errors.New("this system does not say which process connected to a socket")
}

func keepToSelf() {}
