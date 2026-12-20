package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Message payload structure
type Message struct {
	Type     string `json:"type"`               // "text", "image", or "room_stats"
	RoomID   string `json:"room_id"`             // e.g. "ctrlv-a8f3b2"
	Content  string `json:"content,omitempty"`  // Text snippet or base64 image string
	Browsers int    `json:"browsers,omitempty"` // Number of connected browser clients
	CLIs     int    `json:"clis,omitempty"`     // Number of connected CLI clients
	SenderID string `json:"sender_id,omitempty"` // Unique ID of sending client instance
}

// Client is one WebSocket connection. All writes go through a single writePump goroutine
// (gorilla/websocket allows only one concurrent writer), so a slow client can never block
// the room and two goroutines never write to the same connection at once.
type Client struct {
	conn *websocket.Conn
	kind string // "browser" or "cli"
	send chan Message
}

const (
	sendQueueSize = 8
	writeTimeout  = 10 * time.Second
	pingInterval  = 25 * time.Second
)

// enqueue queues msg without blocking. A full queue means the client is too slow: drop it.
// Callers must hold room.mu so the channel cannot be closed concurrently.
func (c *Client) enqueue(msg Message) {
	select {
	case c.send <- msg:
	default:
		log.Printf("[Slow Client] Dropping %s client with a full send queue", c.kind)
		c.conn.Close() // the read loop then fails and unregisters the client
	}
}

// writePump is the only goroutine that writes to the connection: queued messages and pings.
func (c *Client) writePump() {
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	defer c.conn.Close()
	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				return // unregistered
			}
			c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.conn.WriteJSON(msg); err != nil {
				return
			}
		case <-ping.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// Room represents a stateful sync room in RAM
type Room struct {
	ID            string
	Clients       map[*Client]struct{}
	LatestWebText string
	LatestPCText  string
	LatestImage   string
	LastUpdated   time.Time
	mu            sync.RWMutex
}

type Hub struct {
	rooms map[string]*Room
	mu    sync.RWMutex
}

// Room IDs are the only secret protecting a room, so require long, unguessable IDs.
// Keep in sync with service/room.go in the CLI.
const (
	minRoomIDLen   = 16
	maxRoomIDLen   = 64
	maxRooms       = 2000
	maxClientsRoom = 10
)

var roomIDRegex = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func validRoomID(id string) bool {
	return len(id) >= minRoomIDLen && len(id) <= maxRoomIDLen && roomIDRegex.MatchString(id)
}

func NewHub() *Hub {
	return &Hub{
		rooms: make(map[string]*Room),
	}
}

// GetRoom returns the room, creating it if needed. Returns nil when the room limit is reached.
func (h *Hub) GetRoom(id string) *Room {
	h.mu.Lock()
	defer h.mu.Unlock()

	room, exists := h.rooms[id]
	if !exists {
		if len(h.rooms) >= maxRooms {
			return nil
		}
		room = &Room{
			ID:          id,
			Clients:     make(map[*Client]struct{}),
			LastUpdated: time.Now(),
		}
		h.rooms[id] = room
	}
	return room
}

// Background worker to purge stale data and empty inactive rooms after 10-30 minutes
func (h *Hub) StartCleanupWorker() {
	log.Printf("[Init] Auto-Cleanup & RAM Purge Worker Active (5-min interval)")
	ticker := time.NewTicker(5 * time.Minute)
	go func() {
		for range ticker.C {
			h.mu.Lock()
			now := time.Now()
			for id, room := range h.rooms {
				room.mu.Lock()
				if len(room.Clients) == 0 {
					// Clear text/image cache if empty for > 10 minutes
					if now.Sub(room.LastUpdated) > 10*time.Minute && (room.LatestWebText != "" || room.LatestPCText != "" || room.LatestImage != "") {
						room.LatestWebText = ""
						room.LatestPCText = ""
						room.LatestImage = ""
						log.Printf("[Cleanup] Wiped stale text & image RAM cache for empty Room: %s", id)
					}
					// Completely delete empty room from RAM if untouched for > 30 minutes
					if now.Sub(room.LastUpdated) > 30*time.Minute {
						delete(h.rooms, id)
						log.Printf("[Purge] Purged inactive Room from RAM: %s", id)
					}
				}
				room.mu.Unlock()
			}
			h.mu.Unlock()
		}
	}()
}

// BroadcastStats sends connection counts to every client. Caller must hold r.mu.
func (r *Room) BroadcastStats() {
	var browsers, clis int
	for c := range r.Clients {
		if c.kind == "cli" {
			clis++
		} else {
			browsers++
		}
	}
	statsMsg := Message{
		Type:     "room_stats",
		RoomID:   r.ID,
		Browsers: browsers,
		CLIs:     clis,
	}
	for c := range r.Clients {
		c.enqueue(statsMsg)
	}
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow all origins (Zero-Auth / CORS friendly)
	},
}

func main() {
	hub := NewHub()
	hub.StartCleanupWorker()

	// WebSocket Endpoint: ws://localhost:8080/ws?room=room-123&client=browser|cli
	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		roomID := r.URL.Query().Get("room")
		if !validRoomID(roomID) {
			http.Error(w, "invalid or missing room ID (16-64 chars: letters, digits, '-' and '_')", http.StatusBadRequest)
			return
		}

		clientType := r.URL.Query().Get("client")
		if clientType != "cli" {
			clientType = "browser"
		}

		room := hub.GetRoom(roomID)
		if room == nil {
			http.Error(w, "server is at room capacity, try again later", http.StatusServiceUnavailable)
			return
		}
		room.mu.RLock()
		full := len(room.Clients) >= maxClientsRoom
		room.mu.RUnlock()
		if full {
			http.Error(w, "room is full", http.StatusTooManyRequests)
			return
		}

		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		// Max read payload limit (20MB for high-res base64 screenshots)
		conn.SetReadLimit(20 * 1024 * 1024)

		// 60-Second Dead Connection Timeout & Ping/Pong Heartbeat Setup
		conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		conn.SetPongHandler(func(string) error {
			conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			return nil
		})

		client := &Client{conn: conn, kind: clientType, send: make(chan Message, sendQueueSize)}
		go client.writePump()

		// Register client connection
		room.mu.Lock()
		room.Clients[client] = struct{}{}
		room.LastUpdated = time.Now()

		// Push latest room state to the newly connected client
		if room.LatestWebText != "" {
			client.enqueue(Message{Type: "web_exe", RoomID: roomID, Content: room.LatestWebText})
		}
		if clientType != "cli" && room.LatestPCText != "" {
			client.enqueue(Message{Type: "exe_web", RoomID: roomID, Content: room.LatestPCText})
		}
		if room.LatestImage != "" {
			client.enqueue(Message{Type: "image", RoomID: roomID, Content: room.LatestImage})
		}

		// Broadcast connection stats to all clients in room
		room.BroadcastStats()
		room.mu.Unlock()

		go func() {
			time.Sleep(150 * time.Millisecond)
			room.mu.Lock()
			if _, ok := room.Clients[client]; ok {
				room.BroadcastStats()
			}
			room.mu.Unlock()
		}()

		// Read loop
		for {
			var msg Message
			err := conn.ReadJSON(&msg)
			if err != nil {
				break
			}
			msg.RoomID = roomID

			// Refresh connection deadline on active message
			conn.SetReadDeadline(time.Now().Add(60 * time.Second))

			// Save to state & broadcast to room
			room.mu.Lock()
			room.LastUpdated = time.Now()
			switch msg.Type {
			case "web_exe", "text":
				room.LatestWebText = msg.Content
			case "exe_web":
				room.LatestPCText = msg.Content
			case "image":
				room.LatestImage = msg.Content
			}

			for c := range room.Clients {
				c.enqueue(msg)
			}
			room.mu.Unlock()
		}

		// Unregister client on disconnect & broadcast stats update.
		// Closing send (under room.mu) stops the write pump; enqueue never runs after removal.
		room.mu.Lock()
		delete(room.Clients, client)
		close(client.send)
		room.LastUpdated = time.Now()
		room.BroadcastStats()
		room.mu.Unlock()
	})

	// Health check endpoint for Cloud platforms (Render / Koyeb / Fly.io)
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ctrlv relay server is healthy!")
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	fmt.Printf("==================================================\n")
	fmt.Printf("   ctrlv Stateful WebSocket Relay Server v1.0.0  \n")
	fmt.Printf("   Port: %s | Zero-Auth | Auto-Cleanup & Purge   \n", port)
	fmt.Printf("==================================================\n")
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
