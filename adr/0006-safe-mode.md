# ADR-0006: Safe Mode around writes, as an option

**Status:** Accepted
**Date:** 2026-12-25
**Deciders:** forthal

The measurements are from one router, a hAP ax3 with RouterOS 7.25.3. The
acceptance tests repeat on every release what the provider relies on
("Tests"). The first run of them on CHR found that the undo was reported too
early and could be incomplete; "The end of the undo" and decision 2 have what
came out of it.

## Context

A firewall rule in the wrong place, a changed address or a VLAN on the wrong
port can cut Terraform off from the router, and with it the person who runs
it. The change stays, and somebody has to go to the router. The console and
WinBox have Safe Mode against this: what was changed since it was taken is
undone when the session ends without a release. The provider has nothing like
it.

RouterOS has Safe Mode over the API too: `/safe-mode/take`, `release` (keep
the changes), `unroll` (undo them now) and `print`.

Terraform sets a limit: it does not tell a provider when an apply starts or
how it ended. When the resources of the provider are done, Terraform tells it
to stop, waits two seconds, and shows no error from it any more.

### Measurements (2026-12-25, hAP ax3, RouterOS 7.25.3)

**What is undone, and by whom**

| Question | Result |
|---|---|
| Whose changes are undone | Everybody's: of the session that holds Safe Mode, of another API session, of REST and of SSH |
| When | 5 to 7 ms after the holder closed its connection (4 of 4), 1 to 2 ms after `unroll` (3 of 3) |
| `take` while another session holds it, API or console | No error: the answer lacks `ret=true`. Nothing is taken over |
| `release` and `unroll` from another session | Of the **same user**: they work, also on Safe Mode of the console. Of another user, also one of the group `full`: nothing happens, without an error |
| More than 100 changes | The 101st turns Safe Mode off and all of them stay (4 of 4). The holder's `print` shows `enabled=false` with `current=true`; `unroll` and `release` answer `ret=false` after 5 s (`release` once `ret=true` at once, 1 of 9), and closing the connection undoes nothing. Another session can take Safe Mode meanwhile. Changes of other sessions count too |
| Policies | `api` and `read` are enough for `take` and `unroll`; an account that can write needs nothing more |
| Put back | 49 of 58 changes tried, in 25 menus, among them users, groups, SSH keys, WireGuard, bridges, routes, services and the order of firewall rules. A removed item comes back with its `.id` and its place. For fields see "The end of the undo" |
| Not put back | Changing or removing a file, everything in `/certificate` (a removed private key is gone), **the password of a user**, the servers of the NTP client. `/system/history` tells: such a change has an empty `undo`, or no entry. The reverse is not true |
| `/system/history` (2026-12-26) | Has the last 100 changes; reading them takes about 20 ms. A query compares `.id` **as text**: with the changes `*D999` to `*DA0C`, `?>.id=*10000` returns all 100 and `?>.id=*E` none. So for some 100 changes after the numbers get a digit more (`*10`, `*100`, `*1000`) a query for the later changes returns old ones, too, and before that it misses new ones. The same on 7.24.8, 7.25.3 and 7.26rc4 (CHR) |
| REST | `take` over REST **holds after the answer**: all REST connections of a user share one session on the router. Closing them undoes nothing (watched for 25 s). But the router ends that session **10 minutes after it began**, also while it is in use (600 s, 2 of 2), and undoes the change with it: 29 s after `take` in the measurement |
| A restart of the router while Safe Mode is held | **The change stays** (2 of 2) |

**The end of the undo**

| Question | Result |
|---|---|
| `print` shows `enabled=false` | **Not the end.** When a job ends Safe Mode and a rule is among the changes, `print` says so 0.8 to 1.0 s before the changes are gone (10 of 10). They go within some 10 ms, the rule first |
| `take` from another session answers `ret=true` | The end: nothing was left (10 of 10 with such a rule, 24 of 24 with 64 changes) |
| What the holder sees while another session of its user, or a job, runs `unroll` | `enabled=false` with **`current=true`** until the end of the undo (16 of 16 with 60 changes and a rule), the same as after more than 100 changes. At the end `current=false` |
| The holder sees that, and another session takes and releases Safe Mode | RouterOS gives it only after the end, and then the holder's `current` tells: `false` after an undo (16 of 16), `true` after more than 100 changes (8 of 8) |
| The holder sends `release` during such an undo | It waits for the end and answers without `ret=true` (60 of 60) |
| More than 100 changes, then somebody else takes Safe Mode | The first holder sees `current=true` with `enabled=true`. Its `release` and `unroll` answer `ret=false` after 5 s and leave the other one alone (4 of 4) |
| A write is stuck in the connection, a proxy or tunnel keeps the connection after the client dropped it, and the job runs `unroll` | The write arrives when the rule is gone. The session is still there, and carries it out **without Safe Mode: it stays**. The same for a create, an update and a delete (1 of 1 each), also if Terraform was killed |
| The same, and the job ends the session (`/system/script/job/remove` with its id) | The changes are undone and the write is thrown away. A user with the policies `api,read,write` can do it with its own sessions |
| An update of a field that had a value | Put back |
| An update of a field that had **none** (`src-address` of a rule, `disabled` of one that was added without it) | **Stays** (6 of 6), while the other fields of the same update are put back. Such an `undo` is empty, or lacks the field. But an empty `undo` alone does not tell: `dst-port`, the VLAN of an interface, the distance of a route and the order of rules have one, too, and are put back |
| A removed address list entry with a `timeout` | Does not come back |

**Time**

| Question | Result |
|---|---|
| A connection that is cut without being closed | The router ends the session, and undoes the change, after **16 minutes** (962 and 963 s, 5 of 5), and only if it has something to send. An idle session was still there when the measurement ended, after 21 and 26 minutes (6 of 6). TCP keepalive of the client changes neither |
| A job on the router (`/execute`, script `:delay 5s; /safe-mode/unroll`), connection cut | Undone after 6.8 to 7.1 s (3 of 3). The job outlives the connection that started it (3 of 3), and works with the policies `api,read,write`. `/system/script/job/remove` cancels it |
| The same job, looking first whether the session that started it is still there | Undoes after a cut (3 of 3), and leaves the Safe Mode of the next session alone after a closed connection (3 of 3) |
| A write stuck in the cut connection | Reaches the router **after the undo** and stays (3 of 3), unless the provider drops the connection with a reset (3 of 3) |
| When a new firewall rule starts to work | **Up to 1.0 s after the answer to the write.** RouterOS loads the rules at most once a second: at once if the last change was more than a second ago (4 of 4), else up to 1.0 s later. The same for raw rules and with 1000 more rules. An address in a list that a rule uses, and an address limit of the service, work at once |
| `take` and `release` | 2.3 ms together |
| New TLS connection, login and one read | 47 ms |
| A write alone | 1.7 ms over the API, 3.7 ms over REST |
| A write with Safe Mode and a check, without waiting | 51 ms over either |

The delay of the rules decides the cost. A check right after the write passed
in 5 of 6 tries although the rule blocked the provider a moment later. With
1.5 s of waiting the check failed in 6 of 6.

The sequence of decision 2 was tried with a rule that really blocks the API
port, 3 times each. The job was started before `take` here; the order of
decision 2 is in the table above.

| The rule drops | Undone by | Router reachable again |
|---|---|---|
| New connections only | The provider: `unroll` over the open connection | 0.1 s after `unroll` |
| Everything on the port | The job on the router (delay 9 s) | 9.1 to 9.2 s after the write |

The first line needs a router that tracks connections before the rule comes
(2027-01-01, 7.25.3 and 7.26rc4, CHR). With `enabled=auto` RouterOS does that
only while there is a firewall rule, and ends it 4.3 to 5.3 s after the last one
is gone (198 times). A connection that was open before the tracking began is a
new one. If the tracking begins together with a rule that drops new connections,
the rule cuts off the session that added it. `unroll` does not arrive then:
RouterOS still holds Safe Mode, and the answer came after the rule was taken
away.

Two rules, one that drops nothing and then one that drops new connections to the
API, written over the session (in some of the series with a third one, which only
counts):

| The tracking when the rules were written | `unroll` had no answer |
|---|---|
| On, because of a rule that was there before | 0 of 80 |
| Off for 1 s to 15 s | 0 of 90 |
| Off for 0 to 0.8 s | 78 of 78 |

In the last line the tracking was still off after both rules were written, so
they began to work together. That fits a router that loads its rules at most
once a second. An earlier series, with 0, 250 or 750 ms between the two rules, is
not in the table: 198 of 204 had no answer. The one try with an answer in each of
its six runs was the first, when the tracking had been off for longer.

A hAP ax3 with 7.25.3 does the same: 15 of 15 had no answer for 0 to 0.8 s, and
0 of 9 for 1 to 1.4 s. The change of the provider was undone there in 4 of 4
tries.

The provider waits for its job then, as if everything was dropped. Its own
change with only the second rule, on a router without a rule before and with
`safe_mode_timeout = 30`, was undone in 20 of 20 tries, without a job or Safe
Mode left. The error came after 34 s in 19 of them and after 24 s in one; with
the tracking on it came after 22 s (8 of 8 tries).

## Decision

1. **An option of the provider, off by default.**

   ```terraform
   provider "routeros" {
     hosturl           = "apis://router.example"
     safe_mode         = true # or ROS_SAFE_MODE
     safe_mode_timeout = 60   # seconds, or ROS_SAFE_MODE_TIMEOUT
   }
   ```

   `safe_mode_timeout` is the time after which the router undoes the change
   by itself unless the provider has confirmed it: 30 to 3600 seconds, less
   leaves no time for the check.
2. **Safe Mode around the writes, not around the apply.** For a write the
   provider

   1. takes Safe Mode, and goes on only if the answer is `ret=true`,
   2. starts a job on the router that ends the session after
      `safe_mode_timeout`, and with it the Safe Mode, if the session is still
      there. A job that outlives a killed provider does not touch the Safe Mode
      of the next one. `unroll` alone would leave the session, which then
      carries out a write that was stuck,
   3. sends the write,
   4. waits 1.5 s, then checks with a **new** connection, login and one read,
      and tries again until 10 s before the job acts (a port of a bridge may
      need seconds to forward). An open connection proves nothing: a firewall
      that accepts `established` keeps it,
   5. if the check passes: looks whether it still holds Safe Mode, releases
      it, and removes the job. The job goes last: if the connection is lost
      before the release, it still ends Safe Mode, which the router would
      otherwise hold for a quarter of an hour or more. If `print` shows that
      Safe Mode is off, the connection of the check takes and releases it, and
      `print` tells what it was: more than 100 changes, which RouterOS keeps
      and which are good, because the check has passed, or an undo by somebody
      else, which is an error,
   6. if not: sends `unroll` over the open connection. If that is cut too, it
      drops the connection with what is not delivered yet, and waits for the
      job. When it can connect again, it ends the old session on the router,
      which may not know that the connection is gone, and takes Safe Mode for
      a moment: only that shows the end of the undo. If it does not get it, it
      says that it cannot tell, and leaves the job. Then it compares the item
      of each write with that from before, and the write fails with an error
      that says the change was undone, and what of it was not. It also says so
      after a restart of the router, which its uptime shows, or after more
      than 100 changes.

   The resource whose write was undone gets the error, so the state does not
   list what the router does not have; after a failed update it keeps the old
   values. The Terraform SDK does not allow that for sets, such as the ports
   of a rule: it saves the planned ones, until the next plan reads the
   router. A write has `safe_mode_timeout` minus 16.5 s, so that the check
   comes in time. The writes have a connection of their own. Reads of other
   resources go on over the usual one, and are tried once more if the write
   cut them off. A login that the router refuses in the check is final: more
   tries could look like an attack.
3. **Writes that Terraform sends at the same time share one check.** The
   provider takes Safe Mode once for the writes that are waiting, and none of
   them returns before the check has passed. When it fails, all of them are
   undone and all of them get the error, which names them; `-parallelism=1`
   finds the one. A group takes writes for 3 seconds, and at most 50 changes,
   for the limit of 100.

   Amended 2026-12-31: the moves of one `routeros_move_items` wait together, as
   a list can need one for each item. They are sent in their order and share the
   checks, 50 changes in each. After one that fails, the rest are not sent.
4. **It never touches the Safe Mode of somebody else.** `take` cannot take it
   over. Without `ret=true` the provider tries again for 30 s, then fails
   before writing, and names the user and the kind of session that
   `/safe-mode/print` shows. It sends `release` and `unroll` only after its
   own `take` and after `print` said `current=true`, because they would end
   the Safe Mode of the same user in another session. If its own was ended by
   somebody, the write gets an error: the router may have kept the change or
   not, and the next plan shows it.
5. **Only with `api://` and `apis://`.** With an `http://` or `https://`
   `hosturl` the provider refuses `safe_mode` when it starts, and says to use
   `apis://`. Safe Mode does work over REST, but the router ends the session
   every 10 minutes whatever the provider does, and undoes the writes that are
   waiting for their check. A second connection to the API beside REST would
   need another port, open and configured, that users of REST may not have.
6. **What the router cannot undo is written without Safe Mode**: `/file` and
   `/certificate`. They would only cost time, and an error that promises an
   undo would be false. For other writes the provider compares the item before
   the write and after the undo, and the error names the fields that are still
   changed. For what cannot be read (the password of a user) it looks whether
   `/system/history` has an `undo`. The history also tells how many changes a
   group has. After 50 the group takes no more writes, because RouterOS keeps
   everything after more than 100. A single write with more than 50 changes,
   or changes by others during the check, can still go past that.

   Amended 2026-12-26: 2.19.0 asked RouterOS for the later changes and took
   the answer as it was. Around the point where the numbers get a digit more
   - it counted old changes, so a group could end early, and what was written
     before the wrong change stayed,
   - it missed new ones, so a group could get more than 100 changes. RouterOS
     then turned Safe Mode off and kept all of them, **also a change that cut
     the provider off**. That takes writes that make several changes each, or
     many changes by others. It was seen with the fake router only (13 writes
     with 9 changes each, and a rule).

   The provider now makes two requests after each write: for the numbers of
   the whole history, which it compares itself, and then for the `undo` of the
   new ones by their `.id`. Nothing depends on how RouterOS compares numbers.
   Measured with the fake router over a link of 1 MB/s with 40 ms for a round
   trip, 100 changes in the history:

   | Requests after each write | `undo` of 100 bytes | of 64 KB |
   |---|---|---|
   | One: the whole history with `undo` | 125 ms a write | No answer in 5 s: a good group is undone |
   | Two (chosen) | 155 ms | 150 ms |
   | One for the later changes, two only around a digit more | 90 ms, there 160 ms | 90 ms, there 160 ms |

   The third is faster, but undone groups leave gaps in the numbers. After a
   gap of more than 256 it could miss all changes of a group, and the rule that
   cut the provider off stayed. A safeguard has to be simple.

   If RouterOS refuses to show the numbers, nobody knows how many changes the
   group has, and it ends after that write. The price: with an account that
   cannot read the history every write has a check of its own, some 2 s, and
   what was changed before a wrong change stays.

## Limits, for the documentation

- A change of what the provider itself connects with is always undone: the
  address in `hosturl`, the port, certificate or address limit of the
  service, its own account. Make it without `safe_mode`. The password of its
  own account is worse: the check fails and the router does not undo it.
- An update that gives a value to a field without one is not undone. If it
  narrows the rule that lets the provider in, the router stays out of reach.
  The provider then says after `safe_mode_timeout` that it still cannot
  connect.
- What others change on the router while the provider holds Safe Mode is
  undone together with a failed write, and nobody else can take Safe Mode
  meanwhile. During a long apply that is most of the time.
- After a wrong change the router is out of reach until the undo, for up to
  `safe_mode_timeout`: a shorter check would undo changes that only need some
  seconds to work.
- It protects the connection of this provider, not that of other people, and
  only against what shows within the check, not against a lease that expires
  an hour later.
  *Measured 2026-12-31* on 7.24.8, 7.25.3 and 7.26rc4 with an SSTP server that
  goes off (`TestAccServiceOffSafeMode`): when the provider reaches the router
  through the tunnel, the router turns the server on again and the apply
  fails. When only others use it, the server stays off and the apply succeeds.
- Two runs of Terraform, or two `provider` blocks, for one router are
  "somebody else" to each other: one can fail after waiting for 30 s.
- Earlier writes of the same apply stay: it is not a transaction.
- Restarting the router while a change waits for its undo keeps the change.
  Wait for `safe_mode_timeout` instead of pulling the plug.
- Another program with the same user can end the Safe Mode of the provider.
  Give Terraform its own user.

## Cost

One write takes about 1.6 s instead of 2 to 4 ms, nearly all of it waiting
for the firewall rules. Measured with Terraform: 41 resources that do not
depend on each other take 9.1 s instead of 1.3 s to create, in groups of 10,
Terraform's default parallelism, and 11.2 s instead of 2.8 s to destroy. One by
one it would be about 65 s (calculated). Reading, and so a plan without
changes, costs nothing more.

## Options considered

### A. One Safe Mode for the whole apply

Cheap: one check. But the end of the apply is the stop of the provider, two
seconds without a way to report an error. After an undo the state lists
resources the router does not have, a large apply passes 100 changes, which
turns the protection off without an error, and one failure undoes what
Terraform has recorded as done.

### B. Safe Mode around every write, undone when the router notices the lost connection

The state stays true. But when the write cuts off the open connection too,
nobody can send `unroll`, and the router keeps the session: 16 minutes if it
has something to send, and an idle one, as the provider's would be, for
at least 26 minutes. And writes one by one cost 1.6 s each.

### C. B with a job on the router and a shared check (chosen)

The time until the undo is known and set by the user, the state stays true,
and parallel writes share the waiting. The price is more code: a queue, a
job, and more cases that can fail.

### D. Guess from the configuration

The provider could look at a rule before writing it and ask for a
confirmation, as another fork does (`lockout_ack`). It costs no time, but it
stops the usual last rule `drop` of a chain, and does not see a rule with a
matcher that cuts the provider off anyway.

### E. The router's own time limit only, without Safe Mode

A scheduler entry that restores a backup would restart the router and undo
everything since the backup, also what is right.

### F. Only documentation

Users can take Safe Mode in WinBox by hand. It then undoes changes that
Terraform has in its state, and ends at 100 changes.

## Trade-off analysis

The measurements speak for the feature, but not for having it always on. A
change that cuts the provider off is undone reliably and within a known time,
and that is worth much on a router far away. But 1.6 s for each group of
writes is a lot for an apply with hundreds of resources, and other people's
changes can be undone with it. So it is off by default, for the applies that
touch firewall, addresses, bridges, VLANs or routes.

Waiting less would be cheaper and wrong: the check would pass before the rule
works. Checking only "dangerous" menus would be cheaper too, but the list of
them would be a guess, as in option D.

## Tests

On every release of the CI matrix (7.24.8, 7.25.3, 7.26rc2), over the API:

1. A rule that blocks new connections: the resource fails, the rule is gone,
   the state does not have it.
2. A rule that blocks everything: the same, by the job, and a write that was
   on its way does not arrive later: a create, an update and a delete, through
   a proxy that keeps the connection. The router is compared at once and three
   seconds later.
3. Several resources at once, one of which blocks: all fail and are undone.
4. A write that does no harm stays, and the job and Safe Mode are gone.
5. Another session holds Safe Mode, of the same and of another user: the
   provider writes nothing, and that Safe Mode and its changes are still
   there.
6. Somebody ends the provider's Safe Mode: the write gets an error.
7. The provider is killed after the write: undone, and its job does not touch
   the Safe Mode of the next run. An `https://` `hosturl` with `safe_mode` is
   refused.
8. The 101st change turns Safe Mode off and `print` shows it. The provider
   tells that from an undo by another session or a job.
9. The delay of firewall rules is below 1.5 s. If a release needs longer, the
   check would pass too early without anybody noticing.
10. Which resources the router cannot undo: the lifecycle tests compare
    `/system/history` with the list in the documentation.
11. The existing acceptance tests of a few resources with `safe_mode = true`.

The queue and the order of the commands are tested without a router
(`TestSafeMode*`), with a fake one that fails at each step. The tests above are
`TestAccSafeMode*`, with these differences:

- 7: the job is tested with a session that ends without a release. The refusal
  of `https://` needs no router.
- 10: the tests check the password of a user, the NTP servers, a certificate
  and the contents of a file. At run time the provider reads the history, so
  a menu that is not in the documentation gets the note in the error, too.
- 11: `ROS_TEST_SAFE_MODE=1` runs any test with the option (TESTING.md). CI
  does not do it for all: the waiting would multiply its time.

## Consequences

- With the option off nothing changes: it is one more wrapper around the
  client, as `bulk_read_refresh` is.
- The provider depends on a job being able to end another session of its user,
  and on that undoing the changes. That was measured, not found in the
  manual, so test 2 has to run on every release.
- Users of REST have to change `hosturl` to use the option.
- Not measured: WinBox as the holder, and a router with a slower CPU, on which
  a rule may take longer to work.

## Action items

1. [x] The owner decides on the option, its name and decisions 3 to 6
   (2026-12-25: as proposed).
2. [x] Build it with the tests above.
3. [x] Document it with its limits in the provider documentation and
   TESTING.md.
