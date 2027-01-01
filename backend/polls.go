package main

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"strings"
	"time"
	"unicode/utf8"
)

type Poll struct {
	ID       string         `bson:"_id" json:"id"`
	Owner    string         `json:"-"`
	Question string         `json:"question"`
	Options  []string       `json:"options"`
	Counts   []int          `json:"counts"`
	Closed   bool           `json:"closed"`
	Created  time.Time      `json:"created"`
	Voters   map[string]int `json:"-" bson:"voters,omitempty"`
}

func valid(p *Poll) bool {
	p.Question = strings.TrimSpace(p.Question)
	if p.Question == "" || utf8.RuneCountInString(p.Question) > 160 || len(p.Options) < 2 || len(p.Options) > 6 {
		return false
	}
	seen := map[string]bool{}
	for i, v := range p.Options {
		v = strings.TrimSpace(v)
		k := strings.ToLower(v)
		if v == "" || utf8.RuneCountInString(v) > 70 || seen[k] {
			return false
		}
		seen[k] = true
		p.Options[i] = v
	}
	return true
}
func create(c *gin.Context) {
	owner := account(c)
	if owner == "" {
		fail(c, 401, "Sign in to create a poll.")
		return
	}
	var input struct {
		Question string
		Options  []string
	}
	if c.ShouldBindJSON(&input) != nil {
		fail(c, 400, "Invalid poll.")
		return
	}
	p := Poll{ID: token(), Owner: owner, Question: input.Question, Options: input.Options, Created: time.Now()}
	if !valid(&p) {
		fail(c, 400, "Enter a question and 2–6 distinct, nonempty choices.")
		return
	}
	p.Counts = make([]int, len(p.Options))
	if _, e := db.Collection("polls").InsertOne(c, p); e != nil {
		unavailable(c)
		return
	}
	c.JSON(201, p)
}
func mine(c *gin.Context) {
	owner := account(c)
	if owner == "" {
		fail(c, 401, "Sign in first.")
		return
	}
	cur, e := db.Collection("polls").Find(c, bson.M{"owner": owner}, options.Find().SetSort(bson.M{"created": -1}).SetLimit(50).SetProjection(bson.M{"voters": 0}))
	if e != nil {
		unavailable(c)
		return
	}
	rows := []Poll{}
	if cur.All(c, &rows) != nil {
		unavailable(c)
		return
	}
	c.JSON(200, rows)
}
func read(c *gin.Context) {
	var p Poll
	v, _ := c.Cookie("voter")
	projection := bson.M{"voters": 0}
	if idPattern.MatchString(v) {
		projection = bson.M{"question": 1, "options": 1, "counts": 1, "owner": 1, "closed": 1, "created": 1, "voters." + v: 1}
	}
	e := db.Collection("polls").FindOne(c, bson.M{"_id": c.Param("id")}, options.FindOne().SetProjection(projection)).Decode(&p)
	if e == mongo.ErrNoDocuments {
		fail(c, 404, "Poll not found.")
		return
	}
	if e != nil {
		unavailable(c)
		return
	}
	choice, ok := p.Voters[v]
	if !ok {
		choice = -1
	}
	c.JSON(200, gin.H{"poll": p, "choice": choice, "manage": account(c) == p.Owner})
}

// Commit before publishing. A reconnect reads the authoritative snapshot.
func change(c *gin.Context, filter, update bson.M) {
	id := c.Param("id")
	filter["_id"] = id
	filter["closed"] = false
	result, e := db.Collection("polls").UpdateOne(c, filter, update)
	if e != nil {
		unavailable(c)
		return
	}
	if result.ModifiedCount != 1 {
		fail(c, 409, "Poll closed, invalid choice or vote already recorded.")
		return
	}
	bus.Publish(c, "poll:"+id, "changed")
	c.JSON(200, gin.H{"ok": true})
}
func vote(c *gin.Context) {
	var input struct{ Choice *int }
	v, _ := c.Cookie("voter")
	if !idPattern.MatchString(v) || c.ShouldBindJSON(&input) != nil || input.Choice == nil || *input.Choice < 0 || *input.Choice >= 6 {
		fail(c, 400, "Choose a valid option and enable cookies.")
		return
	}
	i := *input.Choice
	key := "voters." + v
	change(c, bson.M{key: bson.M{"$exists": false}, fmt.Sprintf("options.%d", i): bson.M{"$exists": true}},
		bson.M{"$inc": bson.M{fmt.Sprintf("counts.%d", i): 1}, "$set": bson.M{key: i}})
}
func closePoll(c *gin.Context) {
	name := account(c)
	if name == "" {
		fail(c, 401, "Sign in first.")
		return
	}
	change(c, bson.M{"owner": name}, bson.M{"$set": bson.M{"closed": true}})
}
func events(c *gin.Context) {
	ctx := c.Request.Context()
	sub := bus.Subscribe(ctx, "poll:"+c.Param("id"))
	defer sub.Close()
	if _, err := sub.Receive(ctx); err != nil {
		unavailable(c)
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("X-Accel-Buffering", "no")
	messages := sub.Channel()
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		if _, err := fmt.Fprint(c.Writer, "data: refresh\n\n"); err != nil {
			return
		}
		c.Writer.Flush()
		select {
		case <-ctx.Done():
			return
		case _, ok := <-messages:
			if !ok {
				return
			}
		case <-tick.C:
		}
	}
}
