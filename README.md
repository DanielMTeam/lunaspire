 
# <img align="right" src="public/lunaspire.png" alt="lunaspire" title="lunaspire" height="350px" > LunaSpire
<b><i>High-performance CDN engine, with future support for notifications and analytics</b></i>

Initially, **this project was planned as a group of microservices that would solve some of Django's problems** (which, in many ways, concern Python itself; especially its speed)
# Why?

Originally attached to [LunaStore](https://git.myslivets.com/myslivets/project-luna/lunastore), this was a collection of microservices, that would partially replace Django at tasks like user notifications and content delivery. But after the original project grew, we realised it would be better to separate these projects from each other, for our (and your!) convenience.

This project is portable and can be used in your projects as a somewhat alternative to S3 Buckets.

# Available modules
- CDN (lunaspire.cdn) (done) - a fast microservice for sending/receiving files for huge number of users
- Notifications (lunaspire.notifications) (done) - notifications for your website, built on **Redis Sessions**, which allows you to work with large user flows
- Analytics (lunaspire.analytics) (planned) - analytical engine for your project, easily integratable to existing analytics websites like [Umami](https://umami.is/)

# Local Admin UI

LunaSpire ships with a built-in local observability and operations console (embedded directly into the Go binary via `embed.FS`, 100% offline).

- Default URL: `http://127.0.0.1:8081` (isolated from the public `:8080` port)
- `ADMIN_ADDR`: listener address (set to `off` to disable)
- `ADMIN_TOKEN`: optional secret token for bearer/UI login; when unset, only direct loopback requests without proxy headers are allowed

Includes live HTTP traffic/latency telemetry, PostgreSQL & Redis health, CAS deduplication stats, CDN & Notifications explorers, safe image resize cache purge, Go runtime sparklines, and a `development`-only JWT workbench.

**If you'd like to contribute to the project or become a developer, please email us at** questions@myslivets.com
