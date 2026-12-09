# Servera experience design

This document is the source of truth for how Servera looks, reads and behaves. Every screen, control
and sentence in the dashboard should be explainable from it. When the code and this document
disagree, one of them is wrong.

## What Servera is to the person using it

A place where their software lives. They come here to do one of four things:

1. **Ship**: put something new online (an app, a database, a bucket).
2. **Check**: see that everything is fine, quickly, and move on.
3. **Fix**: understand what broke and make it work again.
4. **Change**: adjust a setting, a variable, a domain, a server.

Most visits are *check*. The design is optimised so that a person who opens Servera and sees nothing
wrong can close it within three seconds, sure that nothing is wrong. Everything else is one step
away.

## Principles

**Clarity.** The state of everything is readable at a glance, in words, not only colours. A service
says "Running", "Deploying", "Failed"; a project says "All running" or "1 failed". Numbers
come with their unit and their meaning ("18 objects", "Deployed 2 hours ago").

**Deference.** The person's apps are the content; Servera's interface is the frame. The palette is
black and white, so the only colour on screen means something: green is healthy, red is broken,
amber is in progress, blue is saved but not deployed yet. Nothing is decorative.

**Depth.** Each place shows the most important thing first and the rest on request: a project shows
its services; a service shows its overview; advanced settings sit below the common ones. Nobody
should scroll past things they do not need to reach things they do.

**Direct feedback.** Every action answers immediately: a button shows its work, a deploy appears in
the list the moment it starts, a copied value says "Copied". Nothing happens silently, nothing
needs a refresh.

**Forgiveness.** Destructive actions say exactly what they destroy and what survives ("Data is kept
for 48 hours"), and ask for the name only when the loss is real. Everything that can be undone says
so. Errors say what happened and what to do next.

**One place for each thing.** A setting lives in one place. The same action has the same name
everywhere ("Deploy", never "Ship" in one place and "Release" in another).

## Information architecture

```
Window
├── Home bar                     outside a project (a project has its own bar and rail)
│   ├── toolbar                  logo | workspace · ⌘K search · status · account
│   └── tabs                     Projects · Servers · Settings
├── Content                      the selected place
└── Inspector (when relevant)    the selected thing inside it
```

Outside a project there are only three places, so there is no sidebar. The home bar has two rows,
as Apple separates toolbars (title, search, actions) from tab bars (moving between areas, never
holding actions):

- **Toolbar**: the logo and the workspace, in the project bar's "logo | scope" form; a search field
  that names its shortcut (⌘K: any project or service across projects, the places, New Project,
  Import); one **status** control; the account.
- **Tabs**: Projects, Servers, Settings, underlined like the inspector's tabs.

The status control replaces count badges on tabs (a red number on a navigation item reads as an
unread queue, and badges lose their meaning when overused): a green dot and "Operational", or a
red dot and "N issues". It opens the issues themselves, failed services by project and offline
servers, each a link to where it is fixed. Pages under the tabs have no large title (the tab names
them); their controls form one toolbar row. Inside a project the window
belongs to the project: its own bar, an icon rail and the inspector for the selected item, which
only appears when something is selected; closing it returns to the content without losing context.

### Inside a project

Opening a project gives the window to it:

```
Project window
├── Top bar        logo (back to all projects) · project ▾ / environment ▾ · Activity · Notifications
├── Rail           icons only, the name in a tooltip: Architecture · Observability · Logs · Settings
│                  and the signed-in person at the bottom
└── Framed panel   the selected place, clearly apart from the chrome around it
```

- The **project** and **environment** pickers are searchable lists ("Find a project…", "Find an
  environment…") ending in **New Project** / **New Environment**. Switching the environment keeps
  the place you are in.
- **Architecture** is the canvas. **Observability** is the environment's own dashboard: blocks of
  usage, resource and HTTP charts and logs, added from a sheet with a live preview, on one time
  range, refreshing while Live is on (guide: `docs/guides/observability.md`). Charts draw one
  line per service in a fixed colour slot (the series palette in `index.css`, validated for
  colour-blind separation), one y axis, a legend, and a crosshair listing every value.
  **Logs** is one stream for the environment over any range the store keeps: a search field with a
  small query language and suggestions, a histogram of volume by level, rows tinted by level, a
  line's detail beside the list (fields, metadata, raw JSON, the lines around it, permalink), live
  tail and export (guide: `docs/guides/logs.md`). **Settings** has its own table
  of contents: General, Shared Variables (with its own environment switch, starting on the
  environment in view), Environments (add, rename, delete), Tokens (tokens for this project only,
  for CI and AI agents), Webhooks, and Danger Zone last (remove a service, delete the project).
  Pages carry as little text as possible; an explanation that is really needed sits behind an
  (i) tooltip next to the title.
- **Activity** lists each service's latest deployment, newest first. **Notifications** go out
  through the project's webhooks until an inbox exists.
- The chrome (top bar and rail) sits on the subtle background; the panel is the page background
  with a hairline border and 16 px corners, so the place reads as one sheet.

### Projects (home)

When no project is open, the content area is **Projects**. A header with the title, a search field
(`/`; it matches project, description and service names) and **New**, which opens the new-project palette (`/new`, [Starting a project](../guides/new-project.md)). Under it: the count, a "N failing" chip that filters to them, the sort (Recent
Activity, Name, Date Created) and a grid / list switch; sort and view are remembered.

Each project is a card: its name and description, a star, a small canvas (dotted, like the real one)
with a tile per service in its logo (a red dot when it failed, an amber pulsing dot while it
deploys), and a footer with the environment that matters, "production · 4/4 online" or what is
wrong where ("staging · 1 failed"), "+1" for other environments, and when it last changed. Hovering
a service tile names it and its state; clicking it opens that service in its project. The list view
shows the same facts as rows.

Starred projects (stored per user on the server) get their own **Favorites** row above **All
Projects**; starring moves the card there with a view transition (none with Reduced Motion). An
empty installation shows the first step instead (see *First run*).

### Project

- **Toolbar**: project name, the environment pop-up (production · staging · …), then the actions:
  **Add** (⌘K), and **…** for project settings.
- **Canvas**: services as cards, arranged freely; a dragged card snaps to the dot grid so cards line
  up by themselves, and a translucent halo rings the card under the pointer. A card shows only the icon, the name, the address
  and the state; everything else lives in the inspector. A database's volume hangs under its card as
  a strip with the volume's name. Selecting a card opens the inspector.
- **Connections**: a dashed, right-angled line joins a service to every service it uses, derived
  from its variables: a reference (`${{Postgres.DATABASE_URL}}`, directly or through a shared
  variable) or a private hostname (`postgres.servera.internal`). It leaves and enters on the sides
  that face each other, sliding along them toward the other card (a straight line when the cards
  share a span, ends near the closest corner when they do not), ends in an arrowhead on the
  service used, and re-routes as cards are dragged. Hovering or selecting a service lights its
  connections and sets their dashes flowing; a selected service's neighbours stay readable while
  everything else dims.
- **Inspector**: the selected service. It slides in from the right edge and keeps the canvas visible,
  so the context is never lost.

### Inspector

A floating sheet over the canvas (22 px radius, inset 12 px from the window edges). Under its title,
one row of text tabs over a hairline (the selected one underlined) switches what it shows; the
selected card on the canvas re-centres in the space left of the sheet, lifts, and the others dim.
The sections depend on what the service is, and the first one is always the answer to "is it OK?":

| Service | Sections |
|---|---|
| App | **Overview** · Deployments · Logs · Variables · Settings |
| Database | **Overview** · Database · Backups · Logs · Variables · Settings |
| Bucket | **Overview** · Settings |

**Overview** answers four questions in order, without repeating what the header and the other tabs
show:

1. **Is it OK?** One status word (Online, Failed, Building, Stopped…) and one line of facts: how
   long it has been live, its replicas and server, restarts, disk used. Redeploy and Open sit
   beside it. A failure turns this into a red card: what happened in words (out of memory, the
   build error) and what to do (Redeploy, View Logs).
2. **How do I reach it?** Addresses (Connect for databases): public domains, TCP proxies and the
   private hostname with its port, each with Copy.
3. **How is it doing?** Activity: CPU and memory, plus requests and response time for apps with a
   domain, as tiles with the current value and a chart that shows values on hover. One time range
   (1H, 6H, 24H, 7D) drives every tile; request metrics are kept 24 hours, so 7D says so. With no
   data at all, one line says there is no activity.
4. **What changed?** The last three deploys; each opens its deployment sheet.

Replicas appear only when there is something to say: several of them, or one that is not healthy.

**Deployments** leads with the live deployment in its own card (a green-tinted edge, a LIVE label,
the commit, how long it has been live and how long it took to build), work in flight above it, and
the history below as a quieter list that can hide removed deployments. Every deployment has the same
menu: Redeploy, Roll Back to This, Cancel, Stop.

Opening a deployment slides a **deployment sheet** over the inspector, leaving the inspector's edge
in view so the way back is obvious (Esc, the back arrow or a click on that edge). Its tabs: **Details**
(a status banner, the source with a link to the commit, a timeline of queued → build → deploy →
live with times and durations (the live time is recorded since migration 18; older deployments say
so), and the configuration it ran with, as a summary or as JSON),
**Build Logs** and **Deploy Logs**. It opens on the tab that matters: the logs of the step that
failed or is running, otherwise Details.

**Logs** reads as a table: a time column, the message, and a thin bar per line that turns red for
errors (amber for warnings). `/` focuses the filter, lines can be downloaded, and arrows jump to the
first and newest line. Apps with a domain switch between **Output** and **HTTP** (each request:
method, path, status, duration).

**Variables** starts with the count ("14 Variables") and an (i) that explains references; the
search opens from its icon. Values are masked; a click shows one. Each row keeps one copy button
and a ⋯ menu (Show, Edit, Delete) that appear on hover.

**Settings** is one scrolling page of sections on a rail: General, Source, Networking, Build, Deploy,
Scale, Storage, (Backups), Alerts and Danger Zone, each an icon on a vertical line. A sticky bar on
top holds a filter (`/`; non-matching settings and empty sections hide) and a row of section chips
that follows the scroll. Each setting is a title, at most one line saying what it does, and its
control. Settings most services leave empty stay folded behind a **+ Add** button (root directory,
watch paths, build, start and pre-deploy commands, cron schedule) and have Remove once used; on/off
settings are a row with a switch that opens what they enable (deploy on push, healthcheck, resource
limits, a database's public access). Builder and restart policy are radio lists with a line per
option; watch paths a list edited in place; replicas a stepper; resource limits sliders capped at
the server's capacity. Edits collect in one draft: a floating bar says "Unsaved changes" with
Discard and Save Changes, and saved settings apply on the next deploy.

### Settings

Under the Settings tab, in the same centred column as the home bar: a side list of panes grouped by
whose settings they are (**Installation**: Backups, GitHub, Notifications; **Your account**: API
Tokens), and the selected pane as grouped forms. Following Apple's settings guidance (minimal text,
a description only where the label is not enough) each pane has a title and an (i) for what it
controls, no paragraph. Every group is the same card (18 px corners, hairline) with a short title
("Add a channel", "Email server" with its state), its submit button at the bottom right. API tokens
made by `servera login` ("CLI on …") fold under their own line, so the tokens someone made on
purpose stay in view. A new token asks for its reach as GitHub's fine-grained tokens do: **All
projects** (including later ones) or **Only selected**, and only then a searchable list with the
chosen ones as chips; it cannot be created with "only selected" and nothing chosen. Forms open
filled with what is stored (write-only secrets stay empty, with a hint that empty keeps them);
a hint sits under the field it explains, and only when it is true (the email channel asks for an
email server only while none is set up).

### Servers

Under the Servers tab: one line for the fleet ("2 of 2 servers online"), four tiles for its CPU,
memory, disk and workloads (value, a meter and its total), then one row per server as a meter list
(the dataviz form for several ratios, each against its own limit): state and mesh address, CPU,
memory and disk meters with their figures, workloads, actions. Meters are neutral and turn red only
past 90 %, with the figure red too. Problems come first (offline, waiting to join, not taking new
services). A row opens its details: the facts (endpoint, system, Docker, agent, load, last seen) and
the last 24 hours of CPU, memory and disk as one chart, since they share a unit.

## Flows

### First run

1. **Set up** (once): "Create your account". The setup token field explains itself ("printed by the
   installer"). One button: **Create Account**.
2. **Welcome steps** (`/welcome`): one page each, every one optional and saved on its own:
   Backups (off-site target and recovery key), Notifications, Cloudflare, GitHub, First project.
   The pages are the same sections Settings shows, so nothing is learned twice. **Skip for Now**
   moves on; **Continue** appears once a step is really done. **Finish Later** leaves at any time.
   Leaving half-way loses nothing, because what is done is read from the real state (a target
   exists, a channel exists), not from clicks (NN/g: wizards suit setup, but are not gracefully
   interruptible; this one does not need to be).
3. **Finish setting up** on Projects, for owners: the same items with ticks, until all are done or
   the card is dismissed.
4. **Empty Overview**: one sentence, three choices, each a complete path:
   - **Deploy from GitHub**: pick a repository; Servera creates the project and deploys.
   - **Deploy an Image**: any container image.
   - **Import from Railway**: everything, with data.
   No step asks for something the person cannot answer yet.

### Ship

⌘K (or **Add**) opens one search field with everything that can be added: a repository, an image, a
database, a bucket, an empty service. Choosing one creates it and deploys it; the inspector opens on
its Deployments, where the build streams live.

### Check

Sidebar dots and the Overview answer it without opening anything. Opening a project shows tiles
with state words; opening a service shows Overview.

### Fix

A failed deploy turns its tile red with "Failed". Its Overview leads with **What happened** (the
error and the last lines of the log) and **What to do** (Redeploy, View Logs, Roll Back to the last
working deployment). Crashes show the exit reason ("Out of memory") in words.

### Change

Settings are grouped by intent (Source, Networking, Build, Deploy, Scale, …, Danger Zone), with the
common ones first and rare ones folded. A change that needs a deploy says so in one row at the top
of the inspector: what changed, by name, then **Discard** and **Deploy**.

### Domains

A domain says whether it really works, in words, from a real DNS lookup and HTTPS check: **Live**
(with the certificate's end date), **Waiting for certificate**, **Points to Railway**, **Behind
Cloudflare proxy**, **No DNS record**. Anything short of Live is amber (red only when the check itself failed): the domain is not
broken, only not here yet. **Set Up** opens, in place, what was found, the exact record to create
(copyable), the Cloudflare note when it applies, and **Check Again**. The service Overview shows the
same words beside each address, and **Open** prefers an address that works.
([guide](../guides/domains.md))

When no Cloudflare token is configured, a domain whose nameservers are Cloudflare's says so ("Its
DNS is on Cloudflare. Connect Cloudflare and Servera sets the record up for you"); any other custom
domain asks the question instead.

### Attention

Some things work but need a person: a custom domain that does not point here yet (no record, still
at the old host, behind Cloudflare's proxy), a variable that does not resolve, a variable that still
names a `*.up.railway.app` address, an app with no source. They are neither failures (red) nor
changes waiting for a deploy (blue), so they get their own quiet signal: an **amber triangle that
does not move** (amber that pulses is work in progress).

- A service card shows the triangle and the count at the end of its status row.
- The top bar shows the environment's total next to Activity, only when there is something; it
  opens **Needs Attention**, the items grouped by service.
- The service Overview lists its items under its status, as a **Needs Attention** section.

Each item is one sentence of what is wrong, one of what to do, and where it is fixed (Variables,
Domains, Source); choosing it opens that service on that tab and, in Settings, scrolls to the
section. The rules live on the server (`internal/server/attention.go`) and come with the
canvas; things already handled elsewhere (a domain waiting for its first check, a
certificate being issued) are not listed. A failure is never called "attention": a project with a
failed service says "1 failed".

### Database

A database's **Database** tab is where its data is: a segmented control switches **Data**, **Query**
and **Health**, and the sheet widens while the tab is open (the canvas stays in view on the left).
Data is a list on the left (tables by schema, or a key pattern for Redis) and a grid on the right:
column names with their types, values in mono, NULL as a small italic word, numbers right-aligned.
A row or key opens in a sheet inside the tab, reading first; **Edit** turns values into fields.
Edits follow the change colour: the grid shows staged values in blue under a blue "N changes to
apply" bar with **Discard** and **Apply**, as the canvas does for undeployed changes. Query is
read-only until **Allow Writes**, which outlines the editor in blue. Health leads with findings in
words (the attention colours: amber to act, red when something failed, a green check when all is
well), each with its button, and the numbers come after. Binary values are described, never dumped.
([guide](../guides/databases.md))

Settings → Database lists a Postgres's **Extensions**: the installed ones first, then the rest under
category chips and a search. One that loads at start says so in small grey text; until it is
deployed it reads "Waiting for a deploy" in the change blue, and the service shows the change on
the canvas and in the changes bar ("Extensions loaded at start"), like any other setting. Versions
are not a setting: **Add** offers the newest PostgreSQL, and typing a version ("postgres 16")
shows the earlier majors, each saying what it is for.

**Version** sits above Extensions: four quiet lines (version, image, sorting, size with the free
space) and **Rebuild…** beside the title. The dialog has the same shape as the cutover: choice cards
(version, then sorting, only when there is a choice), a numbered "What happens" list and the space it
needs. While it runs, the four steps tick by in place; once switched, a blue card (the change colour:
it is not settled until finished) says what was verified, with **Roll Back** and **Finish**. A failed
rebuild is one red line that ends with "The database runs as before."

### Moving from Railway

An imported project carries its move until the person finishes it: **Moving from Railway**, a
floating sheet at the canvas's top left (under the changes bar), for the environment in view. It folds
into a pill ("Moving from Railway · 3 of 5"), remembered per project. Its steps are a vertical line of
marks (done green with a check, the current one ringed, work in progress amber and pulsing, a failure
red) and each is read from the real state, never ticked by hand: Services and settings, Copy the data
(each database with what its copy verified, "12 tables, 3,401 rows, the same as on Railway"), Check
the services, Switch traffic (each domain with its state), Remove the project on Railway (a link to
Railway and **Finish**).

**Switch…** opens one confirmation that shows everything before anything happens: the choice for
Railway's apps (*Pause them*, recommended, or *Keep them running*, each saying what it costs), the
steps in order, and every domain with its exact DNS change, or the record to create by hand. While it
runs, the panel lists its steps live; a failure says what happened and that everything was put back.
After the switch, **Move Back** sits next to the result. The import's review step shows the same
domain table before anything is created: where each domain points now, and how it will be switched.
([guide](../guides/import-from-railway.md#moving-from-railway-the-panel))

### Destroy

Deleting asks for the name only for things with data (projects, environments, databases, buckets),
and says what happens to the data. Everything else asks once, plainly.

## Language

- **Buttons and menu items**: Title Case verbs that say what happens: "Deploy", "Add Domain",
  "Reset Credentials", "Delete Project…" (an ellipsis means "asks for more before acting").
- **Descriptions and messages**: sentence case, one sentence where possible, no jargon the person
  did not bring. Say "address", not "upstream"; "server", not "node", except on Servers.
- **States**: Running, Building, Deploying, Failed, Crashed, Stopped, Queued, Removed.
- **Errors**: what happened, then what to do. "The build failed: npm could not find package.json.
  Set the root directory in Settings → Source." Never only "Error".
- **Empty states**: what this place is for, and the first action.
- **Time**: relative for recent things ("2 hours ago"), absolute on hover.

## Visual language

### Colour

Black and white. The accent is the opposite of the background: **black in light mode, white in
dark mode**. Primary buttons, selection and focus use it; everything else is greys.

| Role | Light | Dark |
|---|---|---|
| Background | #ffffff | #000000 |
| Grouped background | #f5f5f7 | #0b0b0c |
| Surface (cards, inspector) | #ffffff | #141415 |
| Raised (rows, controls) | #f5f5f7 | #1c1c1e |
| Separator | rgba(0,0,0,.08) | rgba(255,255,255,.09) |
| Primary text | #1d1d1f | #f5f5f7 |
| Secondary text | #6e6e73 | #a1a1a6 |
| Tertiary text | #86868b | #6e6e73 |
| Accent | #000000 | #ffffff |

Meaningful colour, used only for state: green (#34c759 / #30d158) healthy, amber (#a65f00 / #ff9f0a) in
progress or attention, blue (#007aff / #0a84ff) changed but not deployed, red (#ff3b30 / #ff453a)
broken or destructive. Never as decoration.

The one exception is technology logos: PostgreSQL, Redis, MySQL, MariaDB, MongoDB and Docker
services show their official full-colour logo (Devicon, MIT, kept in `web/src/assets/logos`), a
little larger than line glyphs so their detail reads. Logos drawn in dark ink (MySQL, MariaDB) are
brightened on the dark appearance, where they would disappear. Apps from GitHub keep the
monochrome GitHub mark.

The second exception is the **AI accent**, where Servera hands work to AI agents (the Agents page
and its tab), and it stays quiet, as on the AI pages of companies people trust: a violet → fuchsia →
cyan gradient (`--ai-1`…`--ai-3`, `--ai-gradient` in `index.css`) that is never a fill. It appears as
two soft lights drifting slowly behind the page's opening, a thin line of colour travelling along the
top edge of the prompt to copy, a slow gradient on a few words of the headline, and a small dot (the
Agents tab, the page's badge). Everything else on the page is the usual neutral surfaces, and its one
primary action, Copy prompt, is the ordinary black-and-white button. It is never on a state dot or a
state word, so it is never read as a state; the motion stops for reduced motion. Agents are shown by
their own square marks on their brand's tile (`assets/agents`). Commands and snippets are highlighted
with GitHub's syntax colours (`.syn-*`), which are not state colours either.

### Change

A change to a service's variables (its own or the environment's shared ones) or its settings is
saved at once but only reaches the running containers on the next deploy. Until then the service
is blue everywhere it appears: its card turns blue with an "Edited" tag and "N Changes" in place of
its state, the sidebar shows "Changed", the changed section in the inspector carries a dot, and a
bar at the top of the inspector offers **Deploy Now**. Over the canvas, a blue bar reads "Apply N
changes" with **Details** (which services, how many changes each), **Deploy** (⇧↵) and a menu to
discard everything. The server tells variables apart by
a fingerprint taken when each deployment is built, so a value edited and put back is no change.

The inspector's bar names each change (`DATABASE_URL edited`, `Deploy settings`); in Variables,
added and edited rows turn blue and removed ones stay listed, struck through, until the deploy. **Discard** sits beside Deploy: after a
centred alert that lists what will be restored, the service's own variables and its settings go
back to those of its running deployment, and nothing is redeployed. Shared variables are not
discarded from one service, since every service uses them (ADR 0018).

### Type

The system font (SF Pro on Apple platforms, Inter elsewhere), with SF Mono for code and values.

| Style | Size / weight | Use |
|---|---|---|
| Large Title | 34 / 700, tight | Page titles (Overview, project settings pages) |
| Title | 24 / 700 | Inspector title; 22 / 700 for sheets |
| Title 3 | 17 / 600 | Section titles inside the inspector and settings |
| Headline | 15 / 600 | Tile names, row titles |
| Body | 14 / 400 | Default |
| Callout | 13 / 400 | Rows, descriptions |
| Footnote | 12 / 400 | Secondary details |
| Caption | 11 / 500 | Labels, counts |

### Shape, depth, motion

- Radius: 22–24 px for floating sheets and overview tiles, 18 px for grouped cards, 11 px for
  controls, 6 px for small chips. Controls are 36 px tall.
- Depth from layering, not borders: hairline separators, soft shadows only on things that float
  (menus, dialogs, the inspector).
- Materials: the sidebar and toolbars are translucent with a background blur.
- Motion: short and physical (spring-like ease-out, 200–280 ms). Things move from where they come
  from: the inspector from the right edge, dialogs scale up from 98 %. Reduced Motion turns it off.
- The mark ([brand guide](../brand.md)) opens its road on sign-in and once in the bar; a page or the
  canvas waiting for its content shows the mark opening and closing its road. Lists and panels keep
  their skeletons.

### Feedback

Success is confirmed where the person acted, briefly, and never makes them wait (NN/g on animation
duration, Apple's motion guidance, GitLab's feedback animation):

- **Buttons answer in place.** A save, test or backup button turns for about a second and a half
  into a drawn check and what happened ("Saved", "Backed Up", "Downloaded"), then returns. The
  check draws in 320 ms; the label rises in 180 ms. No toast for these.
- **New rows mark their place.** A channel, webhook, environment or backup that was just added
  rises in and glows green once (1.8 s) where it landed in the list.
- **Removed rows leave in place.** Revoking a token or deleting a channel, webhook or environment
  removes the row as a view transition: the row fades out in 160 ms (ease-in) and the rest close
  up in 240 ms (ease-out), exits faster than entries.
- **Results stay on their object.** A channel's test delivery shows on its row ("Delivered in
  120 ms" or the error) for a few seconds; a saved backup target shows the test it passed under
  the button, and its status card switches with a pop.
- **Toasts** remain for what happens away from the current place (a deploy that started, an
  error from a background action).
- Reduced Motion collapses all of this to instant state changes; the words still change.

### Controls

- **Primary button**: filled with the accent (black / white), one per view at most.
- **Secondary button**: raised grey. **Plain button**: text only, for low-emphasis actions.
- **Destructive**: red text on a hairline (`destructive` button) in lists and danger zones, filled
  red only in the final confirmation.
- **Text tabs** (underlined when selected) for the inspector and the deployment sheet;
  **segmented control** for switching views of the same thing elsewhere.
- **Sheets** for tasks (centred near the top, 32 px padding) and **alerts** for confirmations
  (centred icon, title, two equal buttons; destructive ones ask for the name to be typed).
- **Pop-up button** for choosing one of a list (environment).
- **Grouped rows** (label left, value or control right) for settings and details, inside 18 px
  cards with a 17 px section title above; the danger zone is always its own card, last.
- **Deployments**: in-flight cards, the live card, then History; the commit message leads each
  row and a small uppercase label (LIVE, BUILDING, FAILED, REMOVED) carries the state and its colour.

## Accessibility

Every state has a word, not only a colour. Every control has a label. Focus is always visible (a
ring in the accent colour). Contrast meets WCAG AA in both modes. Everything works from the
keyboard: ⌘K to add or find, ? for shortcuts, Esc to close, 1–5 to switch inspector sections.
