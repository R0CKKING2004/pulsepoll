package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"golang.org/x/crypto/bcrypt"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var db *mongo.Database
var bus *redis.Client
var idPattern = regexp.MustCompile("^[a-f0-9]{32}$")
var usernames = regexp.MustCompile("^[a-z0-9_]{3,32}$")

func env(k, v string) string {
	if x := os.Getenv(k); x != "" {
		return x
	}
	return v
}
func token() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func cookie(c *gin.Context, name, value string, ttl int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(name, value, ttl, "/", "", os.Getenv("COOKIE_SECURE") != "false", true)
}
func fail(c *gin.Context, status int, msg string) { c.AbortWithStatusJSON(status, gin.H{"error": msg}) }
func unavailable(c *gin.Context)                  { fail(c, 503, "Service unavailable. Try again shortly.") }
func account(c *gin.Context) string {
	s, _ := c.Cookie("session")
	if !idPattern.MatchString(s) {
		return ""
	}
	name, _ := bus.Get(c, "session:"+s).Result()
	return name
}
func auth(c *gin.Context) {
	var a struct{ Username, Password string }
	if c.ShouldBindJSON(&a) != nil {
		fail(c, 400, "Invalid login form.")
		return
	}
	name := strings.ToLower(strings.TrimSpace(a.Username))
	if !usernames.MatchString(name) || len(a.Password) < 8 || len(a.Password) > 72 {
		fail(c, 400, "Use 3–32 letters, digits or underscores and an 8–72 byte password.")
		return
	}
	key := "attempt:" + name
	count, err := bus.Incr(c, key).Result()
	if err != nil {
		unavailable(c)
		return
	}
	if count == 1 {
		bus.Expire(c, key, time.Minute)
	}
	if count > 10 {
		fail(c, 429, "Wait one minute before trying again.")
		return
	}
	users := db.Collection("users")
	if c.FullPath() == "/api/signup" {
		hash, e := bcrypt.GenerateFromPassword([]byte(a.Password), 12)
		if e != nil {
			unavailable(c)
			return
		}
		_, err = users.InsertOne(c, bson.M{"_id": name, "hash": hash})
		if mongo.IsDuplicateKeyError(err) {
			fail(c, 409, "Username taken.")
			return
		}
		if err != nil {
			unavailable(c)
			return
		}
	} else {
		var u struct{ Hash []byte }
		if users.FindOne(c, bson.M{"_id": name}).Decode(&u) != nil || bcrypt.CompareHashAndPassword(u.Hash, []byte(a.Password)) != nil {
			fail(c, 401, "Invalid username or password.")
			return
		}
	}
	s := token()
	if bus.Set(c, "session:"+s, name, 24*time.Hour).Err() != nil {
		unavailable(c)
		return
	}
	cookie(c, "session", s, 86400)
	c.JSON(200, gin.H{"name": name})
}

// Accept copied dotenv assignments and quoted values without logging credentials.
func mongoURI(raw string) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "MONGO_URI="))
	if len(s) >= 2 && (s[0] == '"' || s[0] == 39) && s[len(s)-1] == s[0] {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	// Escape literal @ within credentials. Leave pre-encoded passwords unchanged.
	if strings.HasPrefix(s, "mongodb+srv://") {
		authority, _, _ := strings.Cut(strings.TrimPrefix(s, "mongodb+srv://"), "/")
		if i := strings.LastIndexByte(authority, '@'); i >= 0 && strings.Contains(authority[:i], "@") {
			s = "mongodb+srv://" + strings.ReplaceAll(authority[:i], "@", "%40") + s[len("mongodb+srv://")+i:]
		}
	}
	return s
}

// The driver error may include secrets. Return only fixed messages.
func mongoFailure(uri string, err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case !strings.HasPrefix(uri, "mongodb+srv://") && !strings.HasPrefix(uri, "mongodb://"):
		return "MONGO_URI: expected mongodb+srv:// or mongodb://"
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "lookup "), strings.Contains(msg, "dns"), strings.Contains(msg, "srv record"):
		return "MONGO_URI: DNS lookup failed. Check the Atlas hostname and SRV records."
	case strings.Contains(msg, "escape"), strings.Contains(msg, "password"), strings.Contains(msg, "user info"):
		return "MONGO_URI: invalid credentials format. URL-encode the database password once."
	default:
		return "MONGO_URI: invalid connection string. Check host, port and URI options."
	}
}
func main() {
	ctx := context.Background()
	uri := mongoURI(env("MONGO_URI", "mongodb://127.0.0.1:27017"))
	for _, marker := range []string{"<db_password>", "<password>"} {
		if strings.Contains(uri, marker) {
			pw := os.Getenv("MONGO_PASSWORD")
			if pw == "" {
				log.Fatal("MONGO_URI: Atlas placeholder found. Set MONGO_PASSWORD separately.")
			}
			uri = strings.Replace(uri, marker, strings.ReplaceAll(url.QueryEscape(pw), "+", "%20"), 1)
			break
		}
	}
	client, e := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(5*time.Second))
	if e != nil {
		log.Fatal(mongoFailure(uri, e))
	}
	db = client.Database("pulsepoll")
	opt, e := redis.ParseURL(env("REDIS_URL", "redis://127.0.0.1:6379"))
	if e != nil {
		log.Fatal("Invalid Redis settings")
	}
	bus = redis.NewClient(opt)
	// Check both dependencies independently. Never log raw errors or credentials.
	go func() {
		for attempt := 0; attempt < 3; attempt++ {
			check, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			re := bus.Ping(check).Err()
			me := client.Ping(check, nil)
			cancel()
			for name, err := range map[string]error{"Redis": re, "MongoDB": me} {
				status := "connected"
				if err != nil {
					msg := strings.ToLower(err.Error())
					switch {
					case strings.Contains(msg, "auth"), strings.Contains(msg, "wrongpass"):
						status = "authentication failed"
					case strings.Contains(msg, "lookup"):
						status = "DNS failure"
					case strings.Contains(msg, "tls"), strings.Contains(msg, "x509"):
						status = "TLS failure"
					default:
						status = "unreachable; check network access and endpoint"
					}
				}
				log.Printf("Startup check %s: %s", name, status)
			}
			if re == nil && me == nil {
				return
			}
			time.Sleep(15 * time.Second)
		}
	}()
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.SetTrustedProxies(nil)
	r.Use(func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Cache-Control", "no-store")
		if c.Request.Method == "POST" {
			if c.ContentType() != "application/json" || c.GetHeader("X-Pulse") != "1" {
				fail(c, 403, "Invalid request.")
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
		}
		c.Next()
	})
	r.GET("/health", func(c *gin.Context) {
		if bus.Ping(c).Err() != nil || client.Ping(ctx, nil) != nil {
			unavailable(c)
			return
		}
		c.String(200, "ready")
	})
	r.POST("/api/signup", auth)
	r.POST("/api/login", auth)
	r.POST("/api/logout", func(c *gin.Context) {
		s, _ := c.Cookie("session")
		bus.Del(c, "session:"+s)
		cookie(c, "session", "", -1)
		c.JSON(200, gin.H{})
	})
	r.GET("/api/me", func(c *gin.Context) {
		v, _ := c.Cookie("voter")
		if !idPattern.MatchString(v) {
			cookie(c, "voter", token(), 31536000)
		}
		c.JSON(200, gin.H{"name": account(c)})
	})
	r.POST("/api/polls", create)
	r.GET("/api/mine", mine)
	g := r.Group("/api/polls/:id", func(c *gin.Context) {
		if !idPattern.MatchString(c.Param("id")) {
			fail(c, 400, "Invalid poll link.")
			return
		}
		c.Next()
	})
	g.GET("", read)
	g.GET("/events", events)
	g.POST("/vote", vote)
	g.POST("/close", closePoll)
	r.StaticFile("/", "public/index.html")
	r.StaticFile("/app.js", "public/app.js")
	r.StaticFile("/app.css", "public/app.css")
	r.GET("/p/:id", func(c *gin.Context) { c.File("public/index.html") })
	server := http.Server{Addr: ":" + env("PORT", "8080"), Handler: r, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 90 * time.Second}
	log.Fatal(server.ListenAndServe())
}
