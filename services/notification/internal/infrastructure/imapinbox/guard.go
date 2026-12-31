package imapinbox

import (
	"errors"
	"net"
)

const (
	// maxNesting is far above every reply to the few commands sent here. The
	// parser calls itself for each level and would exhaust the stack.
	maxNesting = 1000
	// maxLiteralBytes covers the largest message that is requested.
	maxLiteralBytes = maxMessageBytes + 1<<20
)

var errHostileReply = errors.New("imapinbox: server sent an unusable reply")

// guardedConn checks the decrypted replies before they reach the parser of the
// library, which limits neither nesting nor the announced size of literals.
type guardedConn struct {
	net.Conn
	literal  int64 // bytes of the current literal still to come
	nesting  int   // opening parentheses since the start of the reply
	brackets int
	size     int64 // number in the last braces
	braces   int   // 0 outside, 1 inside, 2 directly after "{n}"
	broken   bool
}

func (c *guardedConn) Read(p []byte) (int, error) {
	if c.broken {
		return 0, errHostileReply
	}
	n, err := c.Conn.Read(p)
	if !c.accept(p[:n]) {
		c.broken = true
		_ = c.Conn.Close()
		return 0, errHostileReply
	}
	return n, err
}

func (c *guardedConn) accept(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if c.literal > 0 {
			skip := min(c.literal, int64(len(data)-i))
			c.literal -= skip
			i += int(skip) - 1
			continue
		}
		b := data[i]
		switch {
		case b == '\n':
			if c.braces != 2 {
				c.nesting, c.brackets = 0, 0
			} else if c.size > maxLiteralBytes || c.brackets != 0 {
				// With open brackets the parser would read the literal as commands.
				return false
			} else {
				c.literal = c.size
			}
			c.braces = 0
		case b == '\r':
		case b == '{':
			c.braces, c.size = 1, 0
		case c.braces == 1 && b >= '0' && b <= '9':
			if c.size = c.size*10 + int64(b-'0'); c.size > 1<<32 {
				return false
			}
		case c.braces == 1 && b == '+':
		case c.braces == 1 && b == '}':
			c.braces = 2
		default:
			c.braces = 0
			switch b {
			case '(':
				if c.nesting++; c.nesting > maxNesting {
					return false
				}
			case '[':
				c.brackets++
			case ']':
				c.brackets--
			}
		}
	}
	return true
}
