package sshx

import (
	"encoding/pem"
	"errors"
)

func pemBytes(b *pem.Block) []byte { return pem.EncodeToMemory(b) }

func errorsAs(err error, target any) bool { return errors.As(err, target) }
