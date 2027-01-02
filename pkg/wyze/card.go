package wyze

import (
	"fmt"
	"strconv"
)

// Card is the microSD card as the camera reported it at the login of this
// session.
type Card struct {
	Status   int `json:"status"`   // 1 ready, 2 no card
	Capacity int `json:"capacity"` // MiB
	Free     int `json:"free"`     // MiB
}

// GetCard returns the card that the camera reported at the login. It sends
// nothing to the camera.
func (c *Client) GetCard() (*Card, error) {
	if c.card == nil {
		return nil, fmt.Errorf("%w: card, the camera did not report one at the login", ErrNotSupported)
	}
	card := *c.card
	return &card, nil
}

func (p *Producer) GetCard() (*Card, error) { return p.client.GetCard() }

// reportedCard reads sdParm from the K10003 cameraInfo. The values are
// strings or numbers. It is nil when the camera reports no status.
func reportedCard(cameraInfo map[string]any) *Card {
	parm, _ := cameraInfo["sdParm"].(map[string]any)
	status, err := strconv.Atoi(fmt.Sprint(parm["status"]))
	if err != nil {
		return nil
	}
	card := &Card{Status: status}
	card.Capacity, _ = strconv.Atoi(fmt.Sprint(parm["capacity"]))
	card.Free, _ = strconv.Atoi(fmt.Sprint(parm["free"]))
	return card
}
