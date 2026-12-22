# ConfigX

Generate a YAML configuration from a JSON Schema written in YAML or JSON.
Use the same schema for terminal prompts, automation and validation.

## Verify a Linux amd64 release

Download the binary archive, source archive and `SHA256SUMS` from the same
release into an empty directory. For v0.1.0, use the following commands
once the release is available. Stop if either checksum fails.

```sh
sha256sum --strict -c SHA256SUMS &&
  tar -xzf configx-v0.1.0-linux-amd64.tar.gz &&
  ./configx-v0.1.0-linux-amd64/configx version
```

Run `./configx-v0.1.0-linux-amd64/configx` to open the launcher. Each binary
archive includes the examples, license, dependency notices, pinned schema
references and a build record. Check the release notes for the commit ID.

## Build and install on Linux

With Go 1.25 or newer and Task v3, run these commands from the repository root.

```sh
task cli:build
./configx --help
```

For a system-wide install on Ubuntu, run the following as your regular user.

```sh
task cli:install
configx --help
```

The install task builds first, then uses `sudo` if needed to install or
replace `/usr/local/bin/configx` with mode `0755`. To test the layout without
elevated privileges, use `task cli:install DESTDIR="$(mktemp -d)"`.

## Commands

Use `configx ACTION CONTEXT [arguments] [options]`. Run `configx` to choose
an action, `configx create` to choose a context, or `configx create config`
to choose a source. Each step also accepts `--help`. The launcher and
command line share the same operations.

| Action | Contexts | Example |
| --- | --- | --- |
| `create` | `config`, `template` | `configx create config -p ubuntu-autoinstall` |
| `edit` | `config`, `template` | `configx edit config host.yaml -o copy.yaml` |
| `validate` | `config`, `template`, `ventoy` | `configx validate config host.yaml --ready` |
| `inspect` | `config`, `template`, `profile`, `schema`, `iso`, `ventoy` | `configx inspect profile ubuntu-autoinstall --filter storage.layout` |
| `list` | `profiles`, `schemas`, `templates` | `configx list templates examples` |
| `export` | `config`, `template`, `env`, `nocloud`, `ventoy` | `configx export nocloud host.yaml -o seed` |

Use `-p` for a built-in profile, `-s` for an explicit schema, `-t` for a
template and `-o` for a destination. Use `--from FILE` to start with an
existing configuration. `-n` checks without saving where available.
Use `--json` for structured output, `-q` to suppress success messages or
`-v` for operation details. `configx version` shows the build version.
For Bash completion in the current shell, run
`source <(configx completion bash)`. Run `configx completion --help` for
other shells.

`list templates` searches one directory for `*.template.yaml` and
`*.template.yml`. `inspect config` shows the format, profile and section
names. `inspect template` also lists the inputs without printing their
values. `export config` and `export template` copy checked bytes to a
destination file. When copying a template with a relative schema reference,
keep the referenced schema at the same relative location.

In a terminal, `configx export ventoy host.yaml` prompts for the ISO path
and staging directory. Supply either option to skip that prompt. Scripts
without a terminal must provide both values.

### Saving files

Batch creation requires `--force` to replace an existing configuration.
Filling a template always requires a new destination.

## Try it

Run `configx` and choose **create → config → From a built-in profile**.
Use ↑ and ↓ to choose, Enter to continue, Esc to go back and Ctrl+C to quit.
For Ubuntu, choose the output format after the profile.

| Profile | Suggested file | Contents |
| --- | --- | --- |
| Ubuntu Autoinstall (cloud-config), the default | `autoinstall.yaml` | `#cloud-config` with settings inside `autoinstall:` |
| Ubuntu Autoinstall (standalone) | `autoinstall.yaml` | Installer settings starting with `version: 1` |
| Ubuntu Autoinstall (installation media wrapper) | `autoinstall.yaml` | Only the top-level `autoinstall:` mapping, without a cloud header |
| Cloud-init | `user-data` | `#cloud-config` with general provisioning settings |

For a Ventoy Ubuntu cloud-init template, choose the first option. This
creates the template only. Match it to the ISO in Ventoy's configuration
and check the target disk before using it. Saving replaces the selected
destination. All Ubuntu choices detect the existing format on edit.
Use **From a JSON schema** for another schema.

To start with installation media, choose **create → config → From an Ubuntu ISO**.
Enter the ISO path and output path, then open **source → id**. Use **Tab**
to complete paths. The launcher also offers **inspect → iso** and
**validate → ventoy** without starting an edit.

To try a custom schema directly from the checkout, run

```sh
./configx create config --schema examples/config.schema.json
./configx validate config --schema examples/config.schema.json config.yaml
```

Interactive generation opens a full-screen editor. Changes stay in
memory until you review and confirm them. At 80 columns or wider, a
syntax-highlighted YAML pane updates after each applied edit. Wider
terminals also show field descriptions alongside the form. Use **F2**
for full-screen YAML at any width.

| Key | Action |
| --- | --- |
| ↑ ↓ or j / k | Move between fields |
| Enter | Open a section, edit a field or apply an answer |
| Space | Toggle a boolean |
| / | Filter the current section by name, then press Enter |
| Esc | Cancel the current input, clear a filter or return to the parent |
| a | Add a list item or a key in an open mapping |
| c | Duplicate the selected list item |
| J / K | Move the selected list item down or up with the filter cleared |
| d | Delete an item or unset an optional property |
| 0 | Apply an empty list or mapping while inside it |
| n | Set a nullable property to null |
| e | Enter raw JSON for a compound leaf |
| b | Reopen the type selector for a root with alternatives |
| u / U | Undo or redo an applied edit, up to 50 steps |
| Mouse wheel or trackpad | Scroll over the YAML preview without changing form focus |
| Tab | Focus the YAML pane or return to the form |
| F1 or ? | Show field help and editor shortcuts |
| Ctrl+F | Find a nested field by path and jump to its nearest editable parent |
| F2 | Toggle full-screen preview |
| F10 | Save the current configuration as a reusable template |
| c in the focused preview | Show masked YAML without line numbers. Drag to select and use your terminal’s Copy shortcut (usually Ctrl+Shift+C on Linux). Esc returns to the preview and restores mouse scrolling. |
| F3 | Compare the applied values with the input file |
| F4 | Reveal or hide the current masked text field while editing |
| F5 | List schema and profile issues, then press Enter to locate one |
| F6 | Set and confirm a new login password at `identity.password` or a cloud user hash field |
| Ctrl+P | Verify a login password against the selected SHA-512 crypt hash without changing it |
| F7 | Edit multiline text. Enter adds a line, Ctrl+S applies, Esc discards |
| F8 | Open the setup checklist and filter by task or section |
| F9 | Read source choices from an Ubuntu ISO |
| Ctrl+O | Import one public key while entering an SSH authorized key |
| r or Ctrl+S | Open review |
| Ctrl+A | Choose a new destination from built-in Ubuntu or cloud-init review |
| s | Confirm the write from a valid review screen |
| d in incomplete review | Save a separate draft and exit |
| Ctrl+C | Cancel without writing |

For fields with a schema enumeration, press **Enter** and type to filter
the allowed values. The Ubuntu profile also offers offline suggestions for
`locale`, `timezone` and `keyboard.layout`. Search for `Italian` or `it_IT`,
use ↑ and ↓ to highlight **Italian (Italy)** and press **Enter** to save
`it_IT.UTF-8` in the form. **Ctrl+E** switches to manual entry for these
suggestions. The installer determines which values it supports.

Type in a choice menu to filter alternatives or enum values. Use the
arrow keys and Enter to select a result. Hover over the YAML pane and
scroll with the mouse wheel or a two-finger gesture in terminals that
forward wheel events. For keyboard scrolling, press **Tab** or **F2**, then use
↑ ↓, Page Up, Page Down, Home or End. Pan long lines with ← →.

While editing a hidden text field, **F4** briefly shows your pending input.
If the input is empty, it shows the saved value without copying it into the
edit buffer. **F4** or **Esc** hides it again. The view closes after 10 seconds
or on the next keypress. Only reveal credentials on a private terminal.
Raw JSON sections have no reveal shortcut. In multiline mode, text you type
is visible. For private scripts and file contents, the editor starts with an
empty replacement and keeps the saved text hidden. Esc cancels the replacement.
Tab completes paths when choosing an ISO, a public key or a new destination.

The preview masks sensitive fields, profile-private sections and values
without an identifiable schema. Selected nested `user-data` settings such
as hostname, locale, keyboard layout and timezone remain visible. Use
`--sensitive user-data.hostname` to hide the target hostname. The preview shows the last applied edit, so press
Enter before inspecting a pending answer. Redaction leaves the output
file unchanged. Keep secrets out of unmarked fields and property names.

The sample service schema requires a database password of at least
12 characters. Password entry is masked. Use a disposable value when
trying the example.

CLI generation defaults to `autoinstall.yaml` for `builtin://ubuntu-autoinstall`,
`user-data` for `builtin://cloud-init` and `config.yaml` for custom schemas.
Interactive generation confirms the destination during review. Use `--output PATH` to choose
another destination. **Output contains plaintext secrets.** The default
output is ignored by Git in this repository. Protect any other paths you
choose. On Unix the CLI writes a private temporary file (0600) in the
destination directory and renames it after validation. Save As creates
the requested new path exclusively so a file that appears during review
cannot be replaced.

## Save and resume a draft

Press **Enter** to apply your last edit, then **Ctrl+S** or **r** to review.
If checks pass, **s** saves to the displayed destination. If the review
shows **Incomplete**, press **d** there to save a private draft and exit.
In the form itself, **d** removes the selected value.

ConfigX prints the new `configx-draft-*.yaml` path beside the requested
destination. The draft includes applied secrets and can be incomplete.
Keep it private. Drafts are unavailable in dry runs and batch mode.

Run `configx`, choose **edit → config** and enter the draft path. **F5** lists the remaining issues.
Saving a completed edit updates the draft in place. For built-in profiles,
press **Ctrl+A** during review to save to a new path. ConfigX refuses an
existing file for Save As. Batch users can supply `--from` and `--output`.

## Repair an existing file

```sh
configx validate config --ready autoinstall.yaml
configx edit config autoinstall.yaml
```

The editor loads the file as supplied, without applying generation
defaults. Press **F5** to inspect problems. Use the arrow keys to select
one and press **Enter** to highlight the field or the nearest editable
section. Array indexes in diagnostics start at zero. For an ambiguous
alternative, select the branch yourself. Press **d** to remove an unknown
property from a closed object.

Press **F3** to see counts and individual entries for additions (+), removals (−) and modifications (~). Private values
stay hidden even when only a secret changed. Use the left and right arrows
to pan long lines. The comparison covers values and ignores formatting.
For generation without an input file, all configured values appear as
additions. Press Esc to return, then **r** to review and **s** to confirm.

Use `edit config --dry-run` to try changes without writing. An unchanged document
keeps its original bytes except for a missing schema comment added on save.
When editing in place, ConfigX carries comments across matching keys and
list items identified by ID, name, path or unchanged scalar value. Changing
those identifiers or removing entries can drop attached comments. Saving
can change formatting and mapping order. The editor checks the
original file contents again just before replacement and refuses changed
or missing files and symlink destinations. This check does not lock the file.

Plain `validate config` checks the applicable schemas and required file header. Add `--ready` to also apply
the matching profile's checks to the file as supplied. Neither command
adds defaults. CLI output lists up to 50 issues and the number omitted.
The TUI lets you scroll through the full list.

## Reusable templates

Choose **create → config → From a template** in the launcher or run

```sh
configx create config -t examples/autoinstall.template.yaml -o autoinstall.yaml
```

The form lists one question per variable and starts at the first unanswered
question. Fixed settings stay in the YAML preview. For a quick trial, use
`--env-file examples/.env.example` to prefill the machine and account names.
The [Ubuntu example](examples/autoinstall.template.yaml) still asks for the
login password and target disk serial. **Installing can erase the selected
disk.** Check the target during review. Give Ventoy the rendered YAML file.

| Placeholder in a YAML value | Behavior |
| --- | --- |
| `${MACHINE_NAME}` | Ask for a value, reusing the answer at compatible occurrences |
| `${LOCALE:-en_US.UTF-8}` | Offer a default when no binding exists |
| `worker-${NUMBER}` | Insert text into a string |
| `$${HOME}` | Write literal `${HOME}`, useful in shell commands |

Use letters, digits and underscores for names, starting with a letter or
underscore. Use placeholders in scalar values, including list items.
A whole-value placeholder uses the schema field's type and available
choices. Put quotes around placeholders inside YAML flow collections.
ConfigX validates the rendered document before saving. It does one pass
over the values and runs no shell commands. Ordinary edits leave dollar
expressions alone.

Readiness checks and deployment exports reject unresolved placeholders in
configuration values. Ubuntu early, late and error commands and cloud-init
`bootcmd` and `runcmd` may contain runtime shell variables. Review those
commands yourself before deployment.

Press **Enter** to answer or change a value. On the Ubuntu login password
field, Enter creates a hash after confirmation and **→** accepts an existing
hash. Files and environment inputs for that field must supply a hash.
Use **F9** to load another environment file while keeping manual answers.
**F5** checks the result, **F8** switches to the full editor after all
questions are answered and **Ctrl+S** opens review. Press **s** to save.
Press **F8** again in the full editor to return to the answers. Edits to
fixed fields are kept and changed answers become manual inputs. If a
repeated variable has conflicting values or an interpolated field changes,
undo the conflicting edit with **u** or finish in the full editor. Returning
to the answers starts a new undo history. Use **F3** in review to compare
the rendered values with the template.
Filling a template always writes a new file. By default `host.template.yaml`
produces `host.yaml`, and `host.yaml` as a template input produces
`host.rendered.yaml`. Use `-o` to choose another destination.

### Generate an environment example

`configx create template` also creates `.env.example` beside the new
template if absent. Pass `--env-example=false` to skip this step.
For existing templates or those created with **F10**, run
`configx export env host.template.yaml`. Use `-o FILE` for another destination. ConfigX writes
one commented assignment per input, without values, defaults or credentials.
It leaves existing files untouched. Copy the example to `.env` and uncomment
the assignments you want to supply. Template filling reports unused file
entries by name and lists missing inputs. Use `-q` to silence batch warnings.

### Edit and validate a template

`configx edit template host.template.yaml` opens existing expressions and
fixed scalar values. A credential placeholder such as `${LOGIN_HASH}`
is visible by name. Its resolved value stays masked. Press **Enter** to change a value or its placeholder,
**F5** to check and **Ctrl+S** to save. Use `-o new.template.yaml` for a copy.
`configx validate template host.template.yaml` checks declarations, defaults
and fixed fields without loading answers. Constraints that depend on answers
are checked when the template is filled. The customization form identifies
manual answers, CLI flags, secret files, environment files, system variables
and defaults.

Deployment checks and exports refuse remaining `${...}` expressions in
settings. Runtime shell expressions in installer command sections and
cloud-init `bootcmd` and `runcmd` are exempt. Verify script contents before
deployment. Use `inspect ventoy` to see mappings without opening the images
and `validate ventoy` for static checks against the actual files.

### Create a template

Choose **create → template**, press **F10** while browsing
an existing configuration, or run `configx create template --from host.yaml`.
**Space** toggles a field between fixed and variable. **Enter** lets you
edit the suggested name. **Ctrl+S** prompts for the new template path.
ConfigX selects recognized credentials automatically and requires a
variable for each. Check fixed values, scripts, comments and identifiers
for private information before sharing. Existing dollar expressions in
fixed text are escaped for the next render.

For batch authoring use field paths, including zero-based list indices.
For rendering use variable names. For example, with an Ubuntu configuration
containing these identity fields, run

```sh
configx create template --from host.yaml -o host.template.yaml --non-interactive \
  --var identity.hostname=MACHINE_NAME --var identity.password=LOGIN_HASH
configx create config -t host.template.yaml --non-interactive -o lab.yaml \
  --set MACHINE_NAME=lab-host --secret-file LOGIN_HASH=/run/secrets/login-hash
```

A missing answer or invalid result stops batch generation. Use
`--non-interactive --dry-run` to check a filled template without writing.

### Local environment files

ConfigX automatically reads **`.env` beside the template**. For creation without a template
it reads **`.env` in the working directory** for schema `x-env` bindings.
The launcher uses the same rules. Editing, validating and creating a
template from an existing file skip automatic loading.

Use `--env-file PATH` to replace the automatic file or `--no-env-file` to
skip it. **File values take precedence over system variables.** Only
`--from-env` enables system variables as a fallback. Interactive answers
and explicit `--set` or `--secret-file` bindings take precedence over both.

```dotenv
MACHINE_NAME=lab-host
LOGIN_NAME=operator
LOCALE=en_US.UTF-8
```

Use one assignment per line. Blank lines, comments, optional `export`,
single-quoted literals and double-quoted escapes are supported. Dollar
signs stay literal, including in password hashes. ConfigX never exports
these values into the process environment. Keep the file private and
use trusted templates and schemas, since they choose which names to read
and where those values appear. For an unfamiliar file use `--no-env-file`
and leave `--from-env` off.

## Automation

Given a password file mounted at `/run/secrets/db_password`, check the
configuration without creating a file. Remove `--dry-run` to write it.

```sh
./configx create config --schema examples/config.schema.json \
  --non-interactive --dry-run \
  --set server.port=9090 --set server.tls=true \
  --secret-file database.password=/run/secrets/db_password
```

For environment input, set `DB_PASSWORD` through your environment or CI
secret store and run the following command.

```sh
./configx create config --schema examples/config.schema.json \
  --non-interactive --from-env --output config.yaml
```

Values take precedence in this order, highest first.

1. Interactive answers, unless `--non-interactive` is set
2. Explicit `--set` or `--secret-file` bindings, last binding wins
3. Schema `x-env` bindings from the local or explicitly selected environment file
4. Schema `x-env` bindings from the system when `--from-env` is enabled
5. Existing YAML or JSON supplied with `--from FILE`
6. Scalar schema defaults

Use `--from config.yaml --only-missing` to focus the first missing
required field in each section. All fields remain accessible for review.
Defaults are applied on loading a section. Generating a separate file
from values rewrites YAML without copying comments or formatting. Validation
checks the file as supplied, without applying defaults. Failures exit
nonzero. Use `--non-interactive` to avoid prompts even in a terminal.

## Automatic schema detection

ConfigX uses the same schema detection for editing, filling templates and validation.
For example, put `service.schema.json` next to `service.yaml` or `service.yml`
and run `configx edit config service.yaml`. To share one schema across several files,
add a [YAML Language Server modeline](https://github.com/redhat-developer/yaml-language-server#using-a-modeline)
among the opening comments.

```yaml
# yaml-language-server: $schema=./schemas/service.schema.json
port: 8080
```

The comment leaves the YAML data unchanged. Relative paths start at the
YAML file’s directory. ConfigX uses the first applicable rule in this order.

1. An explicit `--schema` overrides detection.
2. A leading schema comment selects a local JSON schema or one of the two
   Canonical URLs below. ConfigX maps those URLs to its offline snapshots.
3. A first line of `#cloud-config` selects cloud-init. With an `autoinstall`
   key, ConfigX opens the Ubuntu editor and checks both layers.
4. A sibling `NAME.schema.json` supplies the schema for `NAME.yaml` or `NAME.yml`.
5. Standalone `autoinstall.yaml` and `autoinstall.yml` use the Ubuntu profile.
   ConfigX also recognizes version 1 with installer fields such as `identity`
   or `early-commands`. A version number alone in an unrelated file is ambiguous.

Automatic local references must stay inside the YAML directory or its
subdirectories and fit within 8 MiB. For other locations or remote URLs,
pass a trusted `--schema` explicitly. ConfigX never downloads a schema just
because a file refers to it. Other editors may fetch a modeline URL.
The existing single-document, object-root and schema feature limits apply.

### Default schema comments

`create config` and `edit config` add a schema comment on save for built-in profiles
and local JSON schemas in or below the output directory. ConfigX skips
other locations and custom remote URLs by default. It preserves an existing
modeline on ordinary edits. Adding just the first comment leaves all other
bytes intact, including line endings. A headerless installation-media
wrapper is detected by structure and skips the modeline. The inner
installer schema would describe the wrong document root.

For Ubuntu cloud-config and Ventoy templates, `#cloud-config` remains the
first line. The second line identifies the schema for the entire document.

```yaml
#cloud-config
# yaml-language-server: $schema=https://raw.githubusercontent.com/canonical/cloud-init/main/cloudinit/config/schemas/schema-cloud-config-v1.json
autoinstall:
  version: 1
```

Standalone Ubuntu files use the Subiquity schema instead. To skip adding
a comment, pass `--schema-comment=false`. This preserves existing comments
when there are no other edits. For example, to review an unmarked file
without adding a modeline, run

```sh
configx edit config --schema-comment=false autoinstall.yaml
```

An explicit `--schema-comment` requests a reference even for a public
schema URL. Avoid embedding private URLs. Use `--schema` to override detection.

## Schema sources

`create config`, `edit config` and `validate config` accept a local file or an HTTP(S) URL
through `--schema`. Both sources support JSON and YAML. For example, open
the Ubuntu Autoinstall editor directly with Canonical's schema.

```sh
schema=https://raw.githubusercontent.com/canonical/subiquity/main/autoinstall-schema.json
./configx create config --schema "$schema" --output autoinstall.yaml
./configx validate config --schema "$schema" --ready autoinstall.yaml
./configx edit config --schema "$schema" autoinstall.yaml
```

An explicit URL fetches the schema afresh on each invocation. For repeatable builds, pin a
revision in the URL or use a local copy. Prefer HTTPS and trusted sources,
especially with `--from-env`, since schemas can select environment variables
to include in the output. Only the schema is downloaded. Values files
stay local and external `$ref` downloads remain disabled.

Downloads have a 20-second timeout, an 8 MiB limit and a maximum of five
redirects. HTTPS redirects to HTTP, embedded credentials and URL fragments
are rejected. A download failure leaves the destination unchanged.

## Schema support

See [the example schema](examples/config.schema.json). Use trusted schemas.
Generation walks declared properties alphabetically. Open optional
sections with Enter and fill the fields you need.
In unattended mode an optional section is included when supplied via
values, an override or an enabled environment binding. Use dotted paths
for nested fields. Property names cannot contain dots or equals signs.

- Use Enter to open nested forms, arrays and choices. For a list of
  objects, press **a** to open a new item, edit its fields, then press
  Esc to return to the list. An edit takes effect when applied. Simply
  opening an empty optional section does not create it.
- For free-form mappings, add a key and choose its value type. Schema
  alternatives use a type menu. Common object properties from `allOf`
  are combined and `if` / `then` / `else` can reveal fields and change
  which fields are required. The compiled schema checks the complete
  document. The editor cannot infer a unique form for every possible
  combination of JSON Schema constraints.
- With `--set`, pass arrays as JSON. Free-form objects and alternatives
  without a single declared type also take JSON, including quotes for
  JSON strings. Use `--from` for larger structures.
- The form follows nonrecursive local JSON Pointer references to named
  definitions. External references are disabled. Files must contain one
  object with string keys and no YAML aliases.
- `title`, `description`, `enum` and `default` guide prompts. `readOnly`
  skips a scalar prompt. Use `required` for presence and `minLength` to
  reject empty strings.
- Mark secret strings with `writeOnly: true`, `x-sensitive: true` or
  `--sensitive path`. String fields named `password` and `token` are
  automatically protected. These fields reject schema defaults and
  `--set`. Secret files are UTF-8 text with one trailing LF or CRLF
  removed. For credentials embedded inside complex JSON, use a private
  values file. The CLI cannot identify secrets inside arbitrary JSON.
- Set `x-env` to an environment variable name for an optional binding.
  Use `true` or `false` for booleans and decimal integers for ports.
- Use `additionalProperties: false` on each object to reject extra keys
  in values files. Flag overrides require declared paths.

## Cloud-init and Ubuntu Autoinstall

The built-in profiles use offline snapshots of Canonical's
[cloud-init schema](https://raw.githubusercontent.com/canonical/cloud-init/main/cloudinit/config/schemas/schema-cloud-config-v1.json)
and [Subiquity schema](https://raw.githubusercontent.com/canonical/subiquity/main/autoinstall-schema.json).
ConfigX validates the outer cloud document, the installer settings and
any nested `autoinstall.user-data` separately. The last section configures
the installed system. Press **Enter** on `user-data` in the Ubuntu form to
edit it by field or **e** to enter a JSON object. Its values stay hidden
in the YAML preview. **F5** shows issues before saving.

For general cloud-init provisioning without an installer, use

```sh
configx create config -p cloud-init --output user-data
configx validate config --ready --schema builtin://cloud-init user-data
```

The general cloud-init editor expects a `#cloud-config` header on existing
files. ConfigX uses the schema's module definitions to present fields.
It leaves runtime defaults to cloud-init so unused modules stay absent.

### Ubuntu Autoinstall commands

Use Canonical's full schema directly. The commands below generate the
inner Autoinstall v1 mapping. Supply a precomputed password hash in a
private file. The CLI copies the hash as supplied.

```sh
curl -fsSL https://raw.githubusercontent.com/canonical/subiquity/main/autoinstall-schema.json \
  -o subiquity.schema.json
./configx create config --schema subiquity.schema.json --non-interactive \
  --set version=1 --set identity.hostname=demo-host --set identity.username=demo \
  --secret-file identity.password=/run/secrets/password-hash \
  --set 'packages=["vim","git"]' --set ssh.install-server=true \
  --output autoinstall.yaml
./configx validate config --schema subiquity.schema.json autoinstall.yaml
```

### Interactive walkthrough

`configx` opens the launcher. To open the built-in Ubuntu editor directly, run

```sh
configx create config -p ubuntu-autoinstall --output autoinstall.yaml
```

Use **F8** to open setup from anywhere in the form. A tick means a value
is present, a dash means unset and an exclamation mark points to a section
with issues. **F5** lists the exact issues. The checklist and advanced form
share the same draft and undo history.

1. Open **identity** with Enter. Version 1 is already set.
2. Open **hostname**, fill it in and press Enter. Do the same for
   **username**. With **password** selected, press **F6** to enter and
   confirm a password. ConfigX generates a salted SHA-512 crypt hash
   internally. To supply an existing hash, press Enter and paste it.
   ConfigX checks the shape of a pasted hash.
   To verify it, highlight **password** in the configuration editor, press
   **Ctrl+P**, enter the password and press Enter. Esc cancels the check.
   Verification runs locally and leaves the field unchanged. It supports
   SHA-512 crypt (`$6$`) hashes up to 1,000,000 rounds.
3. Open **groups** and choose **Group list**. Press **a**, type a group
   name and press Enter. Repeat for more groups. The other option,
   **Append or override**, opens separate lists. Esc goes back one level.
4. Configure SSH, packages, storage or other sections as needed. For
   example, open **snaps**, press **a**, open **name** and type the snap
   name. Use Space to toggle **classic**. Press F2 to inspect the YAML.
5. Press **r** to review. Esc returns to editing. Press **s** to confirm
   the destination shown on screen. An existing file is replaced.

#### Choose a storage layout

In either built-in Ubuntu profile, open **storage → Guided layout → Layout type**.
Select **direct** for standard partitions or **lvm** for logical volumes.
The available settings change with the layout. For LVM, **LVM root size**
offers **scaled** or **all**. An encryption passphrase is hidden in the editor
but stored in plaintext in the saved file.

Open **Target disk → Disk serial** and enter the target machine’s ID_SERIAL.
To select by path, open **Target disk → Device path**. The editor displays
the current path and lets you edit it directly. The layout name, serial, model, vendor
and path are visible in the editor, YAML preview and diff. Storage passphrases
stay masked unless you press **F4** in the password field. ConfigX writes
matching rules without probing or modifying any disks.
**Installation can erase the selected drive.** Without a match, Ubuntu normally
selects the largest disk. An empty match can select any disk. Verify the match
and [installer support for your layout](https://canonical-subiquity.readthedocs-hosted.com/en/latest/reference/autoinstall-reference.html#storage)
before booting.

Press **o** on **Target disk** to start an ordered fallback list. An existing
single rule becomes the first entry. Use **a** to add another selector and
**J/K** to change priority. Check the target installer version before using
ordered selectors.

For custom partitioning, choose **Manual actions**. Press **a**, choose the
action type and let ConfigX assign an ID or set your own. The form shows
fields for the chosen action. References offer compatible earlier actions.
The list displays the dependency chain alongside paths and filesystem types.
Use **J/K** to reorder and **F5** to check for duplicate IDs, broken
references, missing inputs or conflicting layouts. These checks do not simulate
the installer. Press **e** on **storage** to replace the entire mapping with JSON.

#### Configure the target network

Open **network** in the built-in Ubuntu editor. Version 2 is filled in when
you configure the section. Choose **Renderer** if you want to specify
NetworkManager or networkd. Select **Ethernet** or **Wi-Fi**, press **a**,
then enter the interface name on the target machine.

- For DHCP, enable **IPv4 DHCP** or **IPv6 DHCP**.
- For static IPv4, turn off **IPv4 DHCP**. Under **Static addresses**, press
  **a** and enter an address with its prefix, such as `192.0.2.10/24`.
  Under **Gateway and routes**, press **a** and enter the router IP in
  **Gateway**. The destination defaults to `default`. Under **DNS → DNS
  servers**, press **a** for each server IP.
- For Wi-Fi, open **Access points**, press **a** and enter the SSID.
  Enter the **Wi-Fi password** in the hidden prompt. For an open network,
  press **0** inside the new SSID to store an empty mapping.

Advanced forms include bridges, bonds, VLANs, tunnels, VRFs, interface
matching and renaming, authentication, MTU, DHCP overrides and routing policy.
Readiness checks cover selected address and interface dependencies, including
cycles. Test advanced settings against the target Netplan renderer.

The YAML preview and diff show the Netplan version and renderer. Interface
names, addresses and Wi-Fi settings stay masked. The saved file contains Wi-Fi
passwords in plaintext. Keep it private. Editing the configuration does
not apply it to the current machine. Existing wrapped Netplan mappings
and additional keys survive guided edits.

#### Review the installation

Press **r** to check disk selection, partitioning and encryption, network
addressing, the account, SSH settings, installation source and shutdown
action. Scroll for individual fields. Review the disk identifiers and verify the match on
the target before installing. Press **Esc** to revise or **s** to save.

#### Check readiness

For built-in Ubuntu configurations, **F5**, `configx validate config --ready` and
batch generation share storage and network checks. They catch conflicting
layouts, incomplete manual actions, malformed IP addresses, routes and DNS
entries and missing Wi-Fi access points. Additional checks include unknown
installer keys, invalid interactive screens, malformed SSH public keys,
duplicate cloud accounts, relative file destinations and missing device
references. Plain `validate config` checks the schema and file format. Target
flags enable readiness checks as well. ConfigX does not simulate Curtin,
run commands from the configuration or verify network reachability.

For the full Subiquity schema, generation requires an identity with
nonblank hostname, username and a hash-shaped password, or a non-empty
`user-data` object in place of identity. With the latter, verify login access
yourself. These checks run during generation and readiness validation. Plain `validate config`
reports schema validity, which permits `version: 1` alone. The
[minimal example](examples/autoinstall.schema.json) remains available
for offline demonstrations.

### Installation media and Ventoy

Choose a trusted ISO with **F9** or pass `--iso`. The built-in reader opens
the ISO read-only and obtains installation choices from
`casper/install-sources.yaml`. Open **source → id** to pick an available
source. A source missing from the selected ISO fails readiness.

**Minimal Ubuntu Desktop** uses `ubuntu-desktop-minimal`. **Full Ubuntu
Desktop** uses `ubuntu-desktop`. Check the edition in the installation
review before saving. Without an ISO, ConfigX suggests common source IDs.
Use **Ctrl+E** for a custom value. Leaving the ID unset lets the installer
use its default.

```sh
configx inspect iso /path/to/ubuntu.iso
configx edit config autoinstall.yaml --iso /path/to/ubuntu.iso
configx validate config --ready autoinstall.yaml --release 26.04 --iso /path/to/ubuntu.iso
configx validate ventoy /path/to/mounted/Ventoy
```

`--release` accepts `24.04` or `26.04` and checks the ISO label when supplied.
Both use the same pinned schema snapshots. This check cannot determine the
installer revision that will run after an online refresh.

`validate ventoy` reads `/ventoy/ventoy.json` and checks explicit Ubuntu images
in `auto_install` against their cloud-config templates. Pass
`--image /iso/custom.iso` for renamed Ubuntu images. It reports when
`autosel` is zero. In that case select the template manually in the boot menu.
The check does not boot the USB, expand variables or process split metadata.

To prepare files in a **new staging directory**, use one of these commands.

```sh
configx export nocloud autoinstall.yaml -o ./nocloud
configx export ventoy autoinstall.yaml -o ./ventoy --image /iso/ubuntu.iso
```

NoCloud export creates `user-data` and `meta-data` with a fresh instance ID.
Ventoy export creates `autoinstall.yaml` and a sample `ventoy.json` pointing
to `/ventoy/autoinstall.yaml`. Merge the mapping into any existing Ventoy
configuration. Keep staged files private. Neither command modifies an
existing destination. Use `--iso` on export to check the source as well.

For direct installation media, pass `--format media` when generating with the built-in
Ubuntu profile. ConfigX emits the headerless `autoinstall:` wrapper. ConfigX recognises this
format on edit and rejects sibling keys. The launcher still defaults to
cloud-config for Ventoy.

### NoCloud delivery

New Ubuntu configurations default to cloud-config. Use
`--format standalone` for the bare mapping or `--format media` for a headerless wrapper. For
[delivery through cloud-init](https://canonical-subiquity.readthedocs-hosted.com/en/latest/tutorial/providing-autoinstall.html),
use `--format cloud-config --output user-data` to create the NoCloud file with the
`#cloud-config` header and a top-level `autoinstall` mapping.

```sh
configx create config -p ubuntu-autoinstall --non-interactive \
  --from autoinstall.yaml --format cloud-config --output user-data
configx validate config --schema builtin://ubuntu-autoinstall --ready user-data
```

With the Ubuntu profile, `edit config`, `validate config` and `create config --from` recognize
that header automatically. They operate on the inner mapping. The editor
preserves sibling cloud-init settings. Use **Cloud-init** to edit those
siblings. Additional cloud-init checks apply to the built-in schemas.
Custom schema paths and URLs use the supplied schema for validation.
The `user-data` file contains secrets. Keep it
private and out of version control.

[Canonical's installer checks](https://canonical-subiquity.readthedocs-hosted.com/en/latest/reference/autoinstall-schema.html)
go beyond schema validation. A saved file does not establish a successful
installation or working login.

## Profiles

The [Ubuntu profile](profiles/ubuntu-autoinstall/profile.yaml) declares the
schema fields used for automatic matching, fixed values, validation rules,
editor order, hints, branch labels and preview privacy. Matching uses the
schema contents and is independent of the file name. The binary embeds
`profiles/*/profile.yaml` at build time. Rebuild after editing a profile.
A schema with no matching profile uses the generic editor.

### Field visibility

A profile can list exact scalar paths in `visible` to show selected fields
inside a `private` section. The Ubuntu profile includes
`storage.layout.match.serial` and `storage.config[].path`, for example.
Schema sensitivity, `--sensitive` and password or token detection take
precedence over visibility. The same rules apply to the installer inside a
cloud-init document. Disk selectors, partition sizes, RAID members, swap
and GRUB settings are visible. Storage keys, recovery locations, connection
details, arbitrary mount options and unrecognized extensions stay masked.

### YAML field order

The profile’s `outputOrder` controls the interactive sections, search results,
review, YAML preview, drafts and saved files. For example, a profile can declare

```yaml
outputOrder:
  "": [version, locale, keyboard, timezone, source, identity]
  identity: [hostname, realname, username, password, groups]
  storage.config[]: [id, type, device, path]
```

The empty path selects the profile root. Use dots for nested mappings, `[]` for each list item and
`*` for named entries such as network interfaces. ConfigX emits the listed keys that are present,
then sorts remaining keys alphabetically. List items keep their original
order. New YAML uses two-space indentation.

The built-in Ubuntu rules apply inside `autoinstall:` and to standalone
files. The built-in cloud-init rules also apply inside `user-data`.
Adding a missing modeline alone leaves key order unchanged. To reorder an
existing file, generate a separate output with `--from` and `--output`.

## Coverage and verification

`configx inspect profile NAME --json` prints JSON describing the compiled forms, nested paths,
alternatives, controls and embedded schema digests. The inventory includes
both direct and wrapped forms, so counts include repeated branches.
`task coverage` compares the forms against the pinned snapshots in
`profiles/schemas.lock.json`. Run `python3 tests/coverage.py --upstream`
to compare with the pinned revisions and Canonical main over the network.

The test matrix round-trips the 32 installer keys and the 99 cloud-config
keys, including 98 keys in target user-data. Those synthetic fixtures test
serialization. They are unsuitable for installation. Some open mappings and
third-party module options still use generic controls. The inventory does
not measure hardware compatibility or successful execution of every module.

## Development

See the [v0.1.0 release checklist](docs/release-v0.1.0.md) for verification
results and publication steps. From a clean Linux amd64 checkout, run
`task release:preview` for local archives and `task release:test` to check
tag handling, reproducibility, source builds and checksum failures in a
temporary clone of HEAD.

Run `task check` for inventory, Go race tests, vet, terminal tests,
delivery checks and disposable seed preparation. The delivery checks use
the installed cloud-init validator when available. Set
`SUBIQUITY_VALIDATOR` to an executable Canonical
`validate-autoinstall-user-data.py` in a prepared checkout for the optional
installer comparison. Run these checks as an ordinary user.

```sh
go test ./...
go vet ./...
task cli:build
export AUTOINSTALL_SCHEMA="$PWD/profiles/ubuntu-autoinstall/subiquity.schema.json"
go test -race -count=1 ./...
python3 tests/launcher.py
python3 tests/actions.py
python3 tests/template.py
python3 tests/network.py
python3 tests/autoinstall.py "$AUTOINSTALL_SCHEMA"
```

The Go matrix visits each declared Subiquity field. It checks scalar
controls, raw overrides, structured editing, undo and redo, redacted
preview, review, resizing and randomized navigation. The optional
Linux terminal suite needs Python 3, PyYAML, jsonschema and
pexpect. It prints the schema digest and checks coverage of the exact set
of top-level keys, so upstream changes are visible. It uses synthetic data
in a temporary directory and never starts an installer. The network test
also generates NetworkManager profiles in an isolated root when the
Netplan generator and configure helper are installed.

### Compatibility boundaries

| Area | Automated evidence | Remaining checks |
| --- | --- | --- |
| Autoinstall | Top-level fixture matrix, guided storage, network and identity workflows | Per-installer behavior and combinations of advanced options |
| Cloud-init | Root and nested round trips, schema comparison, first-boot status | Individual module execution, provider-specific data and external services |
| Storage | Action chains, ordered selectors, visible disk IDs, redaction | Physical drive selection, capacity, firmware bootability and TPM support |
| Network | Address, route and dependency checks, isolated Netplan generation | Target Wi-Fi association, reachability and advanced renderer behavior |
| Ventoy | Static mapping and template checks on a mounted filesystem | Actual boot menu, firmware, dynamic templates and USB delivery |
| Releases | ISO catalog and label checks for 24.04 and 26.04 | Run the VM matrix with all four image types before claiming release coverage |

### Disposable Ubuntu VM tests

The optional [VM test](tests/vm/desktop.py) checks the default schema comment
and boots the ISO directly using NoCloud. It bypasses the Ventoy menu.
The test uses a synthetic account,
a random password hash and [test-only installer settings](tests/vm/desktop.yaml).
The fixture selects a direct disk layout. **Never apply it to a physical
machine.** The script only attaches a fresh, sparse 40 GiB virtual disk for
writing, with read-only installation and seed media. Networking is disabled.
It needs Python 3, PyYAML, pexpect, OpenSSL and genisoimage. Booting also requires
xorriso, qemu-img and qemu-system-x86_64.

```sh
python3 tests/vm/desktop.py --prepare-only
python3 tests/vm/desktop.py --iso /path/to/ubuntu-desktop-amd64.iso
python3 tests/vm/matrix.py --inspect-only /path/to/images/*.iso
python3 tests/vm/matrix.py --require-all /path/to/images/*.iso
```

Use trusted Ubuntu Desktop or Server amd64 ISOs. The single-image runner
selects the ISO default unless given `--source ID`. The matrix lists missing
24.04 and 26.04 LTS images as skipped. With `--require-all`, missing targets
fail the run. The VM
uses four vCPUs and 4 GiB RAM. Point `TMPDIR` at a filesystem with enough
space for the guest. The script prefers KVM, falls back to software
emulation and defaults to a 3600-second timeout. It requires the guest's
early command, a late check for the expected target hostname and user, and
a clean QEMU exit with no installer error marker. It then boots the installed disk
alone, logs in with the disposable account over the serial console and
waits for cloud-init. Temporary guest files are discarded.
