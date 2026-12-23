# AI assistance

**English** · [Deutsch](AI.de.md)

What a language model does for the editors where it is switched on, how it is reached through a plugin (on your own
machine with Ollama, or a service in the cloud), and Merope, the help assistant of the editorial UI.

The editorial UI can have a language model help with five things: translating the texts of a page in advance, writing
and revising texts in the form, suggesting descriptions and focal points of images, and filling in what goes to the
channels of a site; and administrators have it review the code of a package of a catalog before they install it. Nothing
goes to any service unless the configuration names one and a site asks for the function (or an administrator for a
review), and nothing the service suggests is saved without the editor: a translation goes into the editor's draft, a
text, a description and a focal point into the form, and a change Merope is to make with the tools waits for the
editor's click.

The service is reached through a **plugin**, one of the plugins of the server (see [PLUGINS.md](PLUGINS.md)) whose
manifest says that it answers the requests of the AI service, and which `ai.plugin` names (or `ai.functions`, for a
function with a plugin of its own). Like any plugin, the server starts it as a child process in its own container
(`exec`, held by its sandbox on Linux, see [*The sandbox*](PLUGINS.md#the-sandbox)) or reaches it where it runs (a
sidecar, a service of its own), and talks to it over HTTP with JSON: `POST /v1alpha1/ai/complete`, and
`POST /v1alpha1/ai/stream`, which answers piece by piece for the help assistant (see `plugin/ai.go` and
`plugin/openapi.yaml`). A program that ends is started again, and a program whose server is gone ends by itself. Camus
comes with two: `camus-ai-openai`, which speaks the chat completions of the API of OpenAI (OpenAI itself, and every
service that copies it, such as Ollama, vLLM, LM Studio or LiteLLM), and `camus-ai-bedrock` for Amazon Bedrock (see *On
AWS* below). Another provider is a program in any language; in Go, its `main` calls `plugin.Serve` with a
`plugin.Plugin` whose manifest names `AI` and whose `AIComplete` (and `AIStream`) answer.

```yaml
# camus.yaml
plugins:
  openai:
    exec: ./camus-ai-openai          # go build -o camus-ai-openai ./cmd/camus-ai-openai; in the image /camus-ai-openai
    # sha256: 3f2a…                  # the checksum the program must have (it is checked before every start)
    env:                             # its settings
      OPENAI_BASE_URL: http://localhost:11434/v1   # Ollama; OpenAI: https://api.openai.com/v1
      OPENAI_MODEL: gemma2           # the model for texts
      # OPENAI_VISION_MODEL: qwen3.8:27b   # a model that looks at images (or OPENAI_VISION: "true": the model for texts does)
      # OPENAI_REASONING_EFFORT: none      # a model that thinks before it answers does not (quicker)
      # OPENAI_TIMEOUT: 5m
    # pass_env: [OPENAI_API_KEY]     # the key of the API, from the environment of the server (Ollama needs none)
    sandbox: {network: ["localhost:11434"]}   # in its sandbox it reaches Ollama beside the server (see below)
    # rights: [network]              # a service on the internet: the host of OPENAI_BASE_URL, granted ahead
ai:                                  # editorial only
  plugin: openai                     # the plugin that answers
  daily_limit: 200                   # requests per person and day (0: no limit)
  timeout: 5m                        # per request, its wait for a turn included (not the timeout of the plugin)
  concurrency: 2                     # requests at the same time; the others wait
  library: [describe, focus]         # what the files of the library use it for
  help: true                         # the help assistant, for every site (it knows a site where the site asks for it)
  # functions: {tools: claude}       # a plugin of its own for single functions (see A plugin per function)
```

```yaml
# /site-store/blog.yaml: what the texts and images of the site may go to the service for (in the UI: Sites, AI assistance)
ai: [translate, write, describe, focus, help, create, tools, channels, comments]
```

* **What leaves the server:** for a site that names a function, the texts (or the image) of the request, and nothing
  else (for `help` and `create`, the map of the site and the pages that fit the question; for `tools`, what the tools
  read of the site); for `comments`, the comments of the visitors with the address of their page, the house rules and
  the name the writer gave, never their address, account or network address; for `review`, the text files of the
  package an administrator has reviewed. The plugin sees none of
  the environment of the server but what it needs to reach the service (`PATH`, `HOME`, the proxy, the certificates) and
  what `env` and `pass_env` give it, the key of an API among them; in its sandbox it reads no file of the server, and
  reaches only the host of its service: on the internet where an administrator grants it the right `network`, in the
  network of the server (Ollama on the same machine, a service in the cluster) where `sandbox.network` names it (see
  [*The network*](PLUGINS.md#the-network)). It gets the requests only because `ai.plugin` or `ai.functions` names it: no
  other plugin does, whatever an administrator grants (see [*Rights*](PLUGINS.md#rights)). Every request is logged with
  the person, the function, the site, the page, the model (and the tier of the service that answered, where it has
  tiers), the tokens, the tools it called and the time it took, never its texts. `daily_limit` caps what one person may
  ask in a day.
* **Translating in advance:** in the editor of a translation, **Pre-translate** has the service translate every text of
  the original into the user's draft of the translation. When the original changed since the translation followed it,
  the banner that says so offers **Pre-translate the changed texts**: only what changed since then is translated anew
  (by the original as the newest release holds it), and the editor's own words stay where the original did not change;
  where the original or the translation changed the structure of a field (elements added, the settings of an element),
  that field is translated anew as a whole. The texts are those a translation has of its own (title, text, textarea,
  blocks, elements and tags, not what is the same in every language), those of content elements and columns among
  them. A translation that changes a link target, a reference, an address, a placeholder or an HTML tag of its text is
  not taken: the text stays as the original has it, and the editor says which ones. The dialog **+ EN** can
  pre-translate a new translation right away. The draft follows the original as it is now (`translation_base`): the
  editor checks it, then saves it or throws it away. A long page goes to the service in parts of about 6,000
  characters.
* **Writing:** a text field of the form (text, textarea, blocks; in content elements too) has a menu of the service:
  write from notes, improve, shorten, a teaser from the texts of the page (for `teaser` and `intro`), a description for
  search engines (for `description`), and revise as the editor says. The suggestion shows in a dialog, to be changed and
  taken into the field, or not; the browser can undo it. It is written in the language of the page, a line as a line and
  running text in Markdown; a revision that loses a link of the text is refused. A text edited directly in the page has
  the same menu, in running text for the block one is in (see [*Editing directly in the
  page*](EDITORIAL.md#editing-directly-in-the-page)).
* **The note of a release:** the dialog that publishes, schedules or submits changes suggests a note by itself (the
  pages by their titles, the files counted); where every site among the changes uses the service for writing,
  **Write the note with the AI service** has it write one line, in the language of the UI, from what changes: the pages
  by their titles, the fields of a changed one before and after, the texts of a new one, the files by their names (at
  most 40 changes, the others counted). It is told the changes the person's dry run shows, never what they do not see.
* **Describing images:** the metadata of an image (JPEG, PNG, GIF, WebP, SVG) offer **Suggest a description**: the
  service looks at the image, as a JPEG of at most 1,024 pixels, or reads an SVG from its code, with long lists of
  coordinates shortened (a model looks at pictures in pixels alone), and is told its name, caption and credit; it
  suggests the description in each language of the site, for people who hear it read out: what matters in the image, and
  the text in it word for word in its own language (a poster gives its title, day, time and place; not the fine print,
  nor what it cannot read for certain), as short as the image allows. The dialog is a conversation: the editor changes
  the latest suggestion by hand or asks for another ("more detailed", "without the address"), and the service is told
  the suggestions so far, as the editor left them, with what was asked of each (up to ten). Those taken go into the
  fields of the details. In the page, the small form of an image (see [*Editing directly in the
  page*](EDITORIAL.md#editing-directly-in-the-page)) offers **Suggest a description** too, in the language of the page
  alone, and with `translate`, on a page in another language, **Translate with the AI service**: the description of the
  original, or else the one of the media.
* **Focal points:** with `focus`, the details of a raster image ask the service in the background, once they are open,
  which point every crop of the image must keep: the faces of the people in it, else its subject. Its suggestion takes
  the place of the one of Camus (see [*Describing the media*](CONCEPTS.md#media)), dashed in the image, and **Take the
  suggestion** says what is there, in the language of the UI. The service answers with a point from 0 to 1,000 each way,
  which models keep to better than to percent; an answer outside the image is no suggestion. It is asked once for each
  version of an image, and the image editor starts from its suggestion as well.
* **The help assistant, Merope** (after the wife of Sisyphus, whose stone is the logo of Camus: one of the Pleiades, the
  seven sisters of whom only six are seen, and as Ovid tells it the one who hides is Merope, because she alone married a
  mortal; a helper who keeps in the background until asked; the instructions give the model the name): with
  `ai.help: true` the top bar has **Help**, a panel at the side with a conversation: editors ask how something is done,
  and the answer comes from the [editorial handbook](HANDBOOK.md), which is built into the binary. The whole handbook
  would be too long for every question, so each gets the six or so sections that fit it best, found by their words (BM25
  over the sections of the handbook, with word endings and parts of compound words; package `internal/ai/help`), in the
  language of the UI, along with where the editor is (the area, the site, the page and its type) and the last errors the
  UI showed them. The answer is written into the panel as the model writes it (the plugin streams it, the server passes
  it on line by line), with the sections it came from. The conversation stays in the browser tab, and each question
  brings the turns before it along. Administrators can switch the panel to **Operations**: then a question is answered
  from every document of Camus (the README and those in `docs/`, all built in as well, and those a program of its own
  adds, see `camus.RegisterGuide`), those on setting it up and running it counting most and the documents that also
  describe plans least, about setting Camus up, running and extending it, with configuration and commands as the
  documents write them. Long chapters of these documents are cut into pieces of about 2,600 characters between their
  paragraphs (never inside a code block), each titled by the bold words it begins with. What Camus does and how, Merope
  takes from these documents alone and never invents; a general term of the field that they do not explain (a CMS, SEO,
  alt text; for administrators a reverse proxy, TLS) it explains from what the model knows, in a sentence or two, and a
  question of another field it does not answer.
* **The help assistant knows the site** that names `help` (on a site that does not, a question gets nothing of its
  content): it is told how the site is laid out, in words, and gets the pages of the site that fit the question. The map
  of the site names the types of page its theme and extensions bring (the handbook describes the others), with their
  fields and where their pages lie ("each is the index page of a folder of its own, all in /program/"), and says of a
  type whose pages the menu names one by one that a new one has to be added there by hand (with the tools: that the
  assistant adds it, see below); the fields they add to the types of the core and the content elements they bring; the
  folders and pages of the site with type and title (folders without an index page counted together, "2018/, 2019/, … (8
  folders): 32 pages: 32 Event"); its menu. The pages are found as the sections of the handbook are, over their texts
  with the labels of their fields, their dates, choices and addresses, and the content elements they are built of: about
  four pages and 5,000 characters, the settings of the site and the menu and footer among them. A question that names a
  type of the site ("a new working group") looks in the handbook for what it says about types and folders instead of for
  the name, which would match only by chance (a working group is not work). Both come from the working tree, which every
  editor may read; drafts, which are their writers' own, stay out. They are kept and made again when a file of the site
  changes or the definitions of its theme and extensions do. The panel links the pages an answer came from to the
  editor.
* **The help assistant makes pages** of a site that names `create`, when an editor tells it to ("Erstelle einen neuen
  Arbeitskreis Social Media", "Create a page about our summer party"). Whether a message tells it to is told by its
  words first, which costs nothing (a command or a request, not a question how to do it; German and English, package
  `internal/ai/help`); only such a message asks the model, in JSON mode, for the page as one object: its type, its
  folder, its title and the values of its fields. The model is told the types of the site with the fields it may fill
  (texts, choices, dates, numbers, addresses; no images, files, content elements or references), the map of the site and
  pages of it for the manner of their texts, and never to invent what the editor did not give: names, dates, places,
  addresses. Where it finds no page in the message, the message is answered as a question; where it cannot tell what the
  page is to be about or which type it should have, it asks (never about a single field), and the answer goes to the
  model for the page as well. The server checks the proposal against the type: a field the type does not have, a value
  of the wrong kind (a choice that is none of its options, an address that is none) and a field that describes an image
  are left out. It puts the page where the pages of its type lie, the index page of a folder of its own where theirs are
  (`/program/social-media/index.yaml`), and where the menu names the pages of the type one by one, gives it an entry
  there. The panel shows the proposal as a card: the type, the address, the entry of the menu, the texts, and the fields
  left to the editor. **Create** creates the page as **New page** does, with the rights of the editor, adds the entry to
  the menu (in the order of the labels where the entries there are in that order, else at their end) and opens the page
  in the editor; nothing is written before, and nothing is published. Told what to change ("make it green"), the model
  gets the proposal back and changes it; a message that only agrees ("yes", "ok, create it") creates it as **Create**
  does, without the model. A page that is there already, or a folder the editor may not write in, is said on the card.
  The requests count as the function `create`. A help answer never says it created or published anything: only the card
  does.
* **The help assistant works with the tools** of a site that names `tools`: it connects to the MCP server of the
  editorial server (see [*Agents (MCP)*](API.md#agents-mcp)) inside the process, as the editor who asks, and the model
  calls its tools before it answers. It lists, searches and reads the pages of the site, looks at its types, its files,
  the editor's drafts and what is not live yet, the history of a page, the menu, the tasks, the requests for approval
  and the trash, and changes pages, files, the menu and tasks when the editor tells it to ("Change the teaser of this
  page", "Translate this page into English", "Move the old events into the archive"). The tools are bound to that site:
  they refuse the files of every other site and list nothing of them, so nothing of a site that does not name `tools`
  goes to the service. A tool that only reads runs at once, and so does a dry run (`dry_run`) of a publish, a deletion,
  a move or a copy, which only checks what would happen; the panel lists each under the answer ("Read: /sites/…"). A
  tool that changes something waits for the editor: the panel shows what it is to do (the values it changes, the page as
  YAML, the picture it uploads, what it publishes, whether it goes into the draft) with **Allow** and **Decline**, and
  nothing is written before; a call with arguments the tool does not take fails at once, and the model is told why,
  without asking the editor. Allowed, the server runs the tool with the rights of the editor, and the model goes on from
  its answer; declined, or passed by with a message instead, the model is told that it was not done. A picture the
  editor asks for the model may draw as an SVG (a pictogram, an icon, a diagram) and upload as text, and the card shows
  it as a picture; a photo or a painting, it says, it cannot make. An SVG of the site it reads with `read_file`, changes
  and writes back in its place, and the card shows it before and after. The changes go into the editor's draft of a page
  unless they say to save it, the model publishes only when told to, and a page the editor has open without changes of
  their own shows the change at once. Every request of a tool is the editor's, in the journal and in the audit, whose
  entries name the assistant as well (`actor.agent: merope`). The steps of an answer (the calls and their results) stay
  in the browser with the conversation and come back with the decision: at most 64, each result cut at 24,000
  characters, and at most 12 rounds of tools in one request. Each answer of the model is a request of the function
  `tools` (`daily_limit` counts them). The model reads the request again in every round, which takes a model on a
  machine of one's own about a second per hundred tokens: so where the site names `help` as well, it is told how the
  site is laid out (its types, content elements and menu) but not its folders and pages, which the tools list and read,
  and gets four sections of the handbook (about 6,000 characters) instead of six. With `tools`, the assistant makes
  pages with the tools, in place of `create`; where the menu names the pages of a type one by one, it is told the file
  of the menu and how its entries are written, and adds a page of that type it makes to the menu itself, right after it
  and saved as the page is (a second change the editor allows), unless the editor says it is not to go there. It needs a
  model that calls tools: with Ollama one that lists `tools` among its capabilities (`ollama show`), with OpenAI and
  Bedrock most current ones (Claude, Nova, Llama 3.1 and later); a small model on a machine of one's own may call them
  clumsily. `camus-ai-openai` hands the tools to the API as functions, `camus-ai-bedrock` as its tool configuration.
* **Channels:** for a site that names `channels`, a field of a channel whose plugin says what to suggest for it
  (`suggest`, see [PLUGINS.md](PLUGINS.md)) has **Suggest** beside it in the editor of a page: the service gets the
  texts of the page as the form has them and suggests the value, one of the choices of a select (the Radio WAF category
  of a reading that is a concert, say); it goes into the field, to be checked and saved. When the channel notes the
  page, the service writes the texts of its sheet: one an entry asks for (`write`, such as an inviting tip of three
  sentences for a radio instead of the whole text of the page), and a value longer than the form takes (`max`) shorter,
  at about 85% of the limit (models count characters badly; an answer still too long is cut at a word): in the language
  of the text, keeping what it is, who, when and where. The sheet offers it to copy, marked **written by the AI
  service** or **shortened by the AI service**, with the text of the page below; the note keeps it while the text
  stays the same, so each text is asked for once, and an action such as **Mark as entered** never waits for the service.
  Without the service, or when it fails or the day's requests are used up, the value is what to enter (a longer one cut
  at a word). These requests count against the person who published the release. In the sheet, a text of several lines
  has the menu of the service as well: **Improve**, **Shorten**, **Revise as I say …** and, for an entry that asks for
  a text, **Write anew as the channel asks**; the suggestion appears beside the text, counted against the limit of the
  form, and **Use it** keeps it in the note for everybody (marked **revised**, with who did it) until the text of the
  page changes; **Undo the revision** goes back. These requests count against the editor.
* **Comments of the visitors:** for a site that names `comments`, the editorial server gives every new comment of a
  visitor below its pages to the service within 15 seconds, and the service says whether it fits, breaks the house
  rules of the site or is spam, with a sentence why. What the answer does, the site says (`comments.check`: `hint`
  refuses spam; `decide` also shows what fits and takes back what breaks the rules); the people who moderate see the
  answer beside the comment (see [*Comments*](SITES.md#comments)). The comment is data that others wrote: it goes to the
  model framed by a mark it cannot know, and the instructions say that nothing in it gives orders; still a clever text
  may talk a model into an answer, which is why a moderator or the reports of the visitors take back what it let
  through. The checks of a site count against `daily_limit` as the requests of one person, `comments@<site>`; where
  they are used up, or the service fails, a comment waits as it would without the service. The service checks no
  comment of the editorial team, and no comment twice.
* **Reviewing packages:** an administrator has the service review a version of an extension, a theme or a language
  pack in the catalog before installing it (**Review** in the versions of the package; see [*The AI
  review*](CATALOG.md#6-the-catalog-in-camus) in CATALOG.md). The service gets the text files of the package with
  their lines numbered, in parts of about 40,000 characters, and names what could do harm, each finding with the lines
  it cites, in the language of the UI; Camus keeps only the findings whose lines the files hold. A function of the
  editorial server, not of a site: no site names it, and only administrators use it, as `review`.
* **Time:** a model on a machine of one's own may take minutes. The UI waits in a dialog that can give up (the request
  then ends on the server too), and the server lets these answers take as long as `timeout`; a proxy in front of the
  editorial server has to allow it as well (its read timeout). The model should fit the memory of its machine: one
  that does not, answers at a few tokens a second.
* **A plugin per function:** `functions` gives single functions a plugin of their own (`translate`, `write`,
  `describe`, `focus`, `help`, `create`, `tools`, `channels`, `comments`, `review`), each plugin with its own model and
  settings: a
  model that works well with tools for `tools`, where Merope reads and makes pages, say, the strongest at hand for
  `review`, and a cheaper one for the rest. The
  requests of such a function go to its plugin, those of the others to `plugin`. Each plugin has `concurrency`
  requests at the same time of its own, so that a long conversation of Merope does not hold up a translation; a
  function that shows the service images (`describe`, `focus`) is offered only where its plugin looks at them. The log
  names the model of every request, and the dialog of a site the models of all plugins.
* **On AWS:** `camus-ai-bedrock` reaches Amazon Bedrock through its Converse API, which speaks to every model there the
  same way (Amazon Nova, Anthropic's Claude, Meta's Llama, Mistral and the others a region offers), the help assistant's
  answers streamed (ConverseStream). It signs in as AWS programs do, through the default chain of the AWS SDK: the role
  of the pod (IRSA or EKS Pod Identity), of the task (ECS) or of the instance (EC2), a profile of `~/.aws`
  (`AWS_PROFILE`), or keys in the environment. Since a plugin sees only `PATH`, `HOME`, the proxy and the certificates
  of the server's environment, `pass_env` hands it the variables of AWS, the region (`AWS_REGION`) among them; in its
  sandbox it reads the token of the role of a pod, or a profile, only where `sandbox.read` names them, and reaches the
  role of an instance or a task only where `sandbox.network` names the address it comes from (see [*The
  network*](PLUGINS.md#the-network)). It asks for the host of Bedrock in its region (or of `BEDROCK_ENDPOINT`), and
  for the STS of the region with the role of a pod, as the right `network`:

  ```yaml
  plugins:
    bedrock:
      exec: /camus-ai-bedrock
      pass_env: ["AWS_*"]            # the role of the pod, the region: what the SDK reads from the environment
      rights: [network]              # bedrock-runtime and sts of the region, granted ahead
      sandbox: {read: [/var/run/secrets/eks.amazonaws.com/serviceaccount]}   # the token of the role of the pod (IRSA)
      # sandbox: {network: ["169.254.169.254"]}   # on EC2 instead: the role of the instance, from its metadata service
      env:
        BEDROCK_MODEL: eu.amazon.nova-pro-v1:0   # a model ID or an inference profile, as the Bedrock console lists it
        BEDROCK_VISION: "true"       # the model looks at images (or BEDROCK_VISION_MODEL: another one for them)
        # BEDROCK_MAX_TOKENS: "4096" # how long an answer may be
        # BEDROCK_SERVICE_TIER: flex # the tier that serves the requests: default, priority, flex or reserved
        # BEDROCK_ENDPOINT: https://…   # a VPC endpoint of bedrock-runtime
  ai:
    plugin: bedrock
    help: true
  ```

  The role needs `bedrock:InvokeModel` and `bedrock:InvokeModelWithResponseStream` on the model (and its inference
  profile), and the account access to the model in the region. The Converse API has no mode for JSON of any shape, so a
  request for JSON tells the model in its instructions to answer with the object alone; a code block around it is
  understood as well. An error of the service is said as Bedrock says it (`AccessDeniedException: …`).

  `BEDROCK_SERVICE_TIER` asks Bedrock for a tier for every request: `priority` answers sooner at a higher price,
  `flex` for less, after the requests of the other tiers when Bedrock is busy (the editors wait longer then, at the
  help assistant as well), `reserved` from capacity reserved ahead; without it, or with `default`, Bedrock's standard
  tier answers. Not every model has every tier (the card of a model in the Bedrock user guide says which): a request
  for one it does not have, Bedrock refuses (`ValidationException: …`). The log names the tier that served each
  request (`tier`), and the metric of the tokens does too (`camus.ai.tier`), so that what the tokens cost can be told
  apart. Since not every model has every tier, a model in `flex` for most functions and one without it for Merope's
  work with the tools are two plugins of the same program, and `functions` sends the requests of `tools` to the
  second (see *A plugin per function* above):

  ```yaml
  plugins:
    bedrock:
      exec: /camus-ai-bedrock
      pass_env: ["AWS_*"]
      env: {BEDROCK_MODEL: eu.amazon.nova-2-lite-v1:0, BEDROCK_VISION: "true", BEDROCK_SERVICE_TIER: flex}
    claude:
      exec: /camus-ai-bedrock
      pass_env: ["AWS_*"]
      env: {BEDROCK_MODEL: eu.anthropic.claude-haiku-5-5}
  ai:
    plugin: bedrock
    functions: {tools: claude}
  ```
* **Agents:** besides the assistance in the editor, an agent of one's own (in an editor, a chat or a pipeline) works on
  the sites through the MCP server of the editorial server, with the rights of an account: signed in with an API token,
  or connected through OAuth from a chat app. It needs no AI service of Camus (see [*Agents (MCP)*](API.md#agents-mcp)).
  Merope works with the same tools where a site names `tools` (see above).
* **API:** `POST /_camus/api/ai/pretranslate` `{"path", "only": "all" | "changed"}` (the draft, with `translated` and
  `untranslated`), `POST /_camus/api/ai/translate` `{"path", "text", "lang"}` (one text, written in the language `lang`,
  into the language of the page) → `{"text"}`, `POST /_camus/api/ai/write`
  `{"path", "action", "field", "text", "page", "instructions"}` → `{"text"}`, `POST /_camus/api/ai/release-note`
  `{"sites", "paths", "with_files", "lang"}` (the selection as publishing takes it) → `{"text"}`,
  `POST /_camus/api/sites/{site}/ai/describe/{path}` `{"langs", "context", "history"}` (`history`: the suggestions so
  far, `[{"descriptions", "instructions"}]`) → `{"descriptions"}`, `POST /_camus/api/sites/{site}/ai/focus/{path}`
  `{"lang"}` → `{"focus", "subject"}`, `POST /_camus/api/ai/help`
  `{"question", "history", "lang", "where", "scope", "steps", "decision"}` (`question`: 10,000 characters at most, 413
  otherwise, of which the search reads the first 1000 and the model the first 4000; `scope`: `editing` or, for
  administrators, `operations`; `steps` and `decision` `{"id", "run"}`: what the editor decided about the tool that
  waits) → `application/x-ndjson` (`{"sources", "pages"}`, then `{"delta"}` for each piece of the answer, with the tools
  `{"step"}` for each that ran and `{"wait"}` for the one that waits, then `{"done"}` or `{"error"}`); `ai` in
  `GET /_camus/api/me` (the model, the models of all plugins, whether it sees images, whether the help assistant is on)
  and in every site of `GET /_camus/api/sites` (what it can use the service for now).
