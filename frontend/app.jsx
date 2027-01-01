import React, { useState, useEffect, useRef } from "react";
import { createRoot } from "react-dom/client";
import "./style.css";

const id = location.pathname.split("/")[2];
const path = "/api/polls/" + id;
async function api(url, body) {
  const res = await fetch(
    url,
    body
      ? {
          method: "POST",
          headers: { "Content-Type": "application/json", "X-Pulse": "1" },
          body: JSON.stringify(body),
        }
      : {},
  );
  const data = await res.json();
  if (!res.ok) throw Error(data.error || "Please try again.");
  return data;
}
function Login() {
  const [signup, set] = useState(true),
    [error, fail] = useState("");
  async function submit(e) {
    e.preventDefault();
    try {
      await api(
        signup ? "/api/signup" : "/api/login",
        Object.fromEntries(new FormData(e.currentTarget)),
      );
      location.reload();
    } catch (err) {
      fail(err.message);
    }
  }
  return (
    <div className="welcome">
      <div>
        <small>LIVE AUDIENCE POLLS</small>
        <h1>
          Ask a question.
          <br />
          <i>See the results live.</i>
        </h1>
        <p>
          Share one link. Guests vote without signing in, and the results update
          instantly.
        </p>
        <div className="example">
          <div className="line">
            <small>Sample poll</small>
            <span>64 votes</span>
          </div>
          <h3>What should we build next?</h3>
          <Bars
            poll={{
              options: ["Mobile app", "Dark mode", "New themes"],
              counts: [32, 21, 11],
            }}
            choice={-1}
          />
        </div>
      </div>
      <form onSubmit={submit}>
        <small>Creator access</small>
        <h2>{signup ? "Create an account" : "Welcome back"}</h2>
        <p>Create and manage your live polls here.</p>
        <label>
          Username
          <input
            required
            name="username"
            minLength="3"
            maxLength="32"
            autoComplete="username"
            placeholder="Letters, digits or underscores"
          />
        </label>
        <label>
          Password
          <input
            required
            type="password"
            name="password"
            minLength="8"
            maxLength="72"
            autoComplete={signup ? "new-password" : "current-password"}
            placeholder="At least 8 characters"
          />
        </label>
        <strong role="alert">{error}</strong>
        <button>{signup ? "Sign up" : "Log in"}</button>
        <button
          type="button"
          className="quiet"
          onClick={() => {
            set(!signup);
            fail("");
          }}
        >
          {signup ? "Already registered? Log in" : "Create an account"}
        </button>
      </form>
    </div>
  );
}
function Create() {
  const [n, set] = useState(2),
    [rows, show] = useState([]),
    [error, fail] = useState("");
  useEffect(() => {
    api("/api/mine")
      .then(show)
      .catch((e) => fail(e.message));
  }, []);
  async function submit(e) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    try {
      const poll = await api("/api/polls", {
        question: f.get("question"),
        options: f.getAll("option"),
      });
      location.assign("/p/" + poll.id);
    } catch (err) {
      fail(err.message);
    }
  }
  return (
    <div className="welcome">
      <form onSubmit={submit}>
        <small>NEW POLL</small>
        <h2>Ask your audience</h2>
        <label>
          Question
          <input
            required
            name="question"
            maxLength="160"
            placeholder="What should we discuss next?"
          />
        </label>
        {Array.from({ length: n }, (_, i) => (
          <label key={i}>
            Choice {i + 1}
            <input required name="option" maxLength="70" />
          </label>
        ))}
        <div className="line">
          {n < 6 && (
            <button type="button" className="quiet" onClick={() => set(n + 1)}>
              + Add choice
            </button>
          )}
          {n > 2 && (
            <button type="button" className="quiet" onClick={() => set(n - 1)}>
              Remove last
            </button>
          )}
        </div>
        <strong role="alert">{error}</strong>
        <button>Create poll →</button>
      </form>
      <div>
        <small>Your collection</small>
        <h2>Recent polls</h2>
        {!rows.length && <p>Your polls will appear here.</p>}
        {rows.map((p) => (
          <a className="item" href={"/p/" + p.id} key={p.id}>
            {p.question}
            <p>
              {p.closed ? "Closed" : "Open"} · {total(p)} votes
            </p>
          </a>
        ))}
      </div>
    </div>
  );
}
const total = (p) => p.counts.reduce((a, b) => a + b, 0);
function Bars({ poll, choice }) {
  return poll.options.map((v, i) => {
    const count = poll.counts[i],
      percent = Math.round((100 * count) / (total(poll) || 1));
    return (
      <div key={i} className="bar" data-color={i % 3}>
        <div className="line">
          <b>
            {choice === i ? "✓ " : ""}
            {v}
          </b>
          <span>
            {count} · {percent}%
          </span>
        </div>
        <div className="track">
          <div style={{ width: percent + "%" }} />
        </div>
      </div>
    );
  });
}
function Room() {
  const [data, set] = useState(),
    [live, connect] = useState(false),
    [error, fail] = useState(""),
    [busy, lock] = useState(false),
    [copy, label] = useState("Copy link");
  const seq = useRef(0);
  async function refresh() {
    const n = ++seq.current;
    try {
      const snapshot = await api(path);
      if (n === seq.current) set(snapshot);
    } catch (err) {
      fail(err.message);
    }
  }
  useEffect(() => {
    const stream = new EventSource(path + "/events");
    stream.onmessage = () => {
      connect(true);
      refresh();
    };
    stream.onerror = () => connect(false);
    refresh();
    return () => stream.close();
  }, []);
  async function send(action, body) {
    lock(true);
    fail("");
    try {
      await api(path + "/" + action, body);
    } catch (err) {
      fail(err.message);
    } finally {
      await refresh();
      lock(false);
    }
  }
  if (!data) return <p>{error || "Opening poll…"}</p>;
  const { poll, choice, manage } = data;
  return (
    <article>
      <div className="line">
        <small>
          {poll.closed ? "CLOSED" : live ? "● LIVE" : "RECONNECTING…"}
        </small>
        <b aria-live="polite">
          {total(poll)} {total(poll) === 1 ? "vote" : "votes"}
        </b>
      </div>
      <h2>{poll.question}</h2>
      {poll.closed ? (
        <p>Voting has ended. Here are the final results.</p>
      ) : choice >= 0 ? (
        <p>Vote recorded · {poll.options[choice]}</p>
      ) : (
        <>
          <p>Choose one answer. Your vote is final.</p>
          {poll.options.map((v, i) => (
            <button
              key={i}
              className="option"
              disabled={busy}
              onClick={() => send("vote", { choice: i })}
            >
              {v}
            </button>
          ))}
        </>
      )}
      <strong role="alert">{error}</strong>
      <h3>Results</h3>
      <Bars poll={poll} choice={choice} />
      <hr />
      <label>
        Share this poll
        <div className="line">
          <input
            readOnly
            onFocus={(e) => e.target.select()}
            value={location.origin + location.pathname}
          />
          <button
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(
                  location.origin + location.pathname,
                );
                label("Copied ✓");
              } catch {
                label("Select link");
              }
            }}
          >
            {copy}
          </button>
        </div>
      </label>
      {manage && !poll.closed && (
        <button
          disabled={busy}
          className="quiet"
          onClick={() =>
            confirm("End voting permanently?") && send("close", {})
          }
        >
          Close poll
        </button>
      )}
    </article>
  );
}
function App() {
  const [user, set] = useState(null);
  useEffect(() => {
    api("/api/me")
      .then(set)
      .catch(() => set({ error: true }));
  }, []);
  return (
    <>
      <svg
        className="silk"
        viewBox="0 0 1440 650"
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        {Array.from({ length: 38 }, (_, i) => (
          <path
            key={i}
            d={`M-10 ${160 + i * 9} C400 ${820 - i * 13} 540 ${230 + i * 17} 950 ${335 + i * 5} S1310 ${18 + i * 11} 1450 ${42 + i * 7}`}
          />
        ))}
      </svg>
      <header>
        <a className="brand" href="/">
          <svg
            aria-hidden="true"
            viewBox="0 0 40 40"
            width="38"
            height="38"
            fill="none"
            stroke="currentColor"
          >
            <path d="M20 1 39 20 20 39 1 20Z" />
            <path
              d="M13 18v7m7-15v20m7-16v11"
              strokeWidth="3"
              strokeLinecap="round"
            />
          </svg>
          PulsePoll
        </a>
        {user?.name ? (
          <button
            className="quiet"
            onClick={async () => {
              await api("/api/logout", {});
              location.assign("/");
            }}
          >
            Log out · {user.name}
          </button>
        ) : id ? (
          <a href="/">Create a poll →</a>
        ) : (
          <small className="tag">Real-time voting</small>
        )}
      </header>
      <main>
        {!user ? (
          "Loading…"
        ) : user.error ? (
          "Unable to connect. Reload to retry."
        ) : id ? (
          <Room />
        ) : user.name ? (
          <Create />
        ) : (
          <Login />
        )}
      </main>
    </>
  );
}
createRoot(document.getElementById("app")).render(<App />);
