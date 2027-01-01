# PulsePoll

A live audience poll with a shareable link. Creators sign up and can revisit or permanently close their polls. Guests can vote without an account.

## Run on Windows, macOS or Linux

Start Docker Desktop with Linux containers. Open a terminal in the extracted PulsePoll directory containing compose.yaml.

    docker compose up --build

Open http://localhost:8080 after startup. Check http://localhost:8080/health for "ready". Stop with Ctrl+C and run docker compose down. MongoDB persists in the data volume. Redis sessions may expire after a restart.

## Verify

Create an account, enter a question and two distinct choices, then copy the link to a private window. Vote there while watching the first window. Check that the bar moves immediately. Close the poll as its owner and verify that the guest sees final results.

For an automated test on a disposable local instance, run these commands in another terminal. This creates a test user and poll.

    python -m pip install playwright
    python -m playwright install chromium
    python smoke.py

## Design

- frontend contains React and esbuild. The Docker build bundles JS and CSS. Gin serves them with the API on one origin.
- backend/main.go handles routes, bcrypt password hashes and 24-hour Redis sessions with HttpOnly cookies. POST requests require JSON and a custom header. Secure cookies are on by default. Compose disables them for local HTTP only.
- backend/polls.go checks question length, 2–6 distinct choices and account access. MongoDB stores the accounts and polls. An atomic update checks that the option exists, the poll is open and this voter has no recorded choice before counting a vote. Only the owner can close voting.
- Redis Pub/Sub sends a change notification after each successful update. Gin streams notifications to browsers using Server-Sent Events. React fetches the latest counts on each signal. Reconnection and a 25-second heartbeat recover missed changes.
- One vote per browser cookie is a convenience for informal polls. Clearing cookies or switching browsers allows another vote. The embedded voter map and one Redis subscription per connected viewer target small groups. For larger audiences use a separate indexed vote collection, shared subscriptions and request rate limits.

## Host as one web service

Push this directory as the repository root. Choose a Docker web service using the root Dockerfile. Provision MongoDB with read/write access to the pulsepoll database and Redis with TCP Pub/Sub support. Allow the host to connect. Set MONGO_URI and REDIS_URL as private environment variables using provider connection strings with TLS (mongodb+srv and rediss). Keep credentials out of Git. Use HTTPS, leave COOKIE_SECURE unset and use the platform PORT (default 8080). Set the health path to /health. Disable proxy buffering for event streams. Repeat the two-window test on the public URL before sharing.
