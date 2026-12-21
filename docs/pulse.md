# Pulse

[Pulse](https://github.com/aurimasniekis/go-pulse) is the event bus of the
homelab stack, built on NATS JetStream. Cirrus publishes weather, warning,
rule and provider events to it, so other services can react to them.
Foreman, home automation and notifications are examples. The events
themselves are defined in the [event model](event-model.md).

## Connecting

Open **Settings → Pulse** (permission `publishing:manage`) and fill in:

| Field | Meaning |
|---|---|
| Enabled | Publish to Pulse. Off: events are still recorded and sent to webhooks. |
| URL | NATS URL, such as `tls://pulse.example.com:4222` |
| Prefix | Subject prefix, `evt.cirrus` by default |
| Credentials | A NATS `.creds` file for a Cirrus user. It is stored encrypted and never shown again. |
| CA | Pulse's CA certificate in PEM, when it is not publicly trusted |
| Weather / Warning / Rule / System events | Which domains go to Pulse |

**Test connection** connects with the saved settings. The page shows the
connection state, the outbox backlog, and the last error. The `pulse`
health check reports an error state, but it is not required for
readiness: weather keeps working without Pulse, and events wait in the
outbox.

### Credentials

Create a Pulse user (NATS credentials) for Cirrus that may **publish**
only to its prefix, `evt.cirrus.>`, and needs no subscribe permission.
Upload its `.creds` file in the settings page. If you change the prefix,
change the publish permission to match.

Credentials are required. Pulse accepts no connection without them, so
Cirrus refuses to enable publishing until a `.creds` file is stored. It
also refuses to remove the stored file while publishing stays enabled.
The file must be one Pulse issued: its user JWT carries a
`pulse-client:` tag.

### Streams

The JetStream stream that stores events must capture `evt.cirrus.>`.
Pulse's default event stream covers `evt.>`; if yours is split by
producer, add the subjects. Each event's id is the JetStream message ID
(`Nats-Msg-Id`), so a retried publish is deduplicated within the stream's
duplicate window.

## Delivery guarantees

- Events are written to the outbox (`event_outbox`) in the transaction of
  the change that caused them, then published by the relay. A crash
  between the commit and the publish loses nothing: the relay publishes
  after the restart.
- Publishing retries with backoff while Pulse is unreachable. Messages
  older than 7 days are dropped from the outbox.
- `cirrus_pulse_outbox_pending` (Prometheus) is the backlog.

## Subjects

```
evt.cirrus.weather.conditions_changed.<location>
evt.cirrus.weather.precipitation_started.<location>
evt.cirrus.weather.precipitation_stopped.<location>
evt.cirrus.weather.forecast_updated.<location>
evt.cirrus.alert.{issued,updated,ended}.<location>
evt.cirrus.rule.{triggered,resolved}.<location>
evt.cirrus.provider.{failing,recovered}.<provider>
```

`<location>` is the location slug. Renaming a location's slug changes its
future subjects; the old slug stays as an alias in the API, but
subscriptions must be updated.

## Foreman

Scenario: a weather rule triggers, and Foreman starts a task that looks
deeper and acts.

1. In Cirrus, create a rule with **Publish events** on, for example
   *precipitation probability ≥ 70% in the next 2 hours at `home`*. Turn
   on **Rule events** under Settings → Pulse.
2. In Cirrus, create an **MCP client** for Foreman under MCP & Events:
   - grant it `home`, history days as needed, and approximate coordinates;
   - copy the token.
3. In Foreman, add Cirrus as an MCP server:
   - URL `https://cirrus.example.com/mcp`;
   - header `Authorization: Bearer <token>`.
4. In Foreman, create a task whose prompt explains what to do on rain,
   with the Cirrus MCP server (and, if wanted, Chronicle's) among its
   tools.
5. In Foreman, create a **Pulse trigger** for the task:
   - subject `evt.cirrus.rule.triggered.home`, or
     `evt.cirrus.rule.triggered.>` for all locations;
   - optionally a condition on `data.rule == "rain-soon"`.

   The event's `data` becomes the run's input. It includes the rule, the
   location, and the condition values that triggered it.
6. When the rule triggers, the run starts. The agent can then:
   - call `get_weather_forecast` or `find_weather_windows` on Cirrus for
     details;
   - check the calendar through Chronicle;
   - report.

A rule publishes once when it triggers and once when it resolves. Repeated
collections of the same forecast do not trigger again, and a provider
outage never resolves it (see the [weather model](weather-model.md#rules)).
So the task runs once per episode, not once per forecast fetch.

## Without Pulse

Webhooks (MCP & Events → Webhooks) carry the same events over HTTPS,
signed with HMAC. See [integrations](integrations.md#webhooks).
