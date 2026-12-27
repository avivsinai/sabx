# SABnzbd CLI Command Reference

Complete command reference for `sabx`. Run `sabx <command> --help` for details.

## Queue Commands

### List and inspect
```bash
sabx queue list                   # All queue items
sabx queue list --active          # Currently downloading
sabx queue list --search "term"   # Filter by name
sabx queue list --limit 10        # Limit results
sabx queue list --json            # JSON output
```

### Add downloads
```bash
sabx queue add url <url>                # Add from URL
sabx queue add url <url> --cat movies   # With category
sabx queue add url <url> --priority 2   # With priority (-1=low,0=normal,1=high,2=force)
sabx queue add file <path>              # Add local NZB file
sabx queue add local <server-path>      # Add file already on SAB server
```

Add options: `--cat`, `--priority`, `--script`, `--password`, `--name`

### Queue control
```bash
sabx queue pause                  # Pause all
sabx queue resume                 # Resume all
sabx queue purge --all            # Remove all items, keep partial downloads as orphans
sabx queue purge --search "term"  # Remove matching items, keep partial downloads as orphans
sabx queue purge --all --with-data   # Remove all items and their downloaded data
sabx queue sort <name|age|size|eta>  # Sort queue (eta = share left to download)
sabx queue sort name --desc       # Sort descending
```

### Item operations
```bash
sabx queue item show <nzo-id>           # Show item details
sabx queue item pause <nzo-id>          # Pause specific item
sabx queue item resume <nzo-id>         # Resume specific item
sabx queue item delete <nzo-id>         # Delete from queue
sabx queue item delete <nzo-id> --with-data  # Also delete files
sabx queue item priority <nzo-id> <-1..2>    # Set priority (or low, normal, high, force)
sabx queue item move <nzo-id> top       # Move to top
sabx queue item move <nzo-id> bottom    # Move to bottom
sabx queue item move <nzo-id> up        # Move up one position
sabx queue item move <nzo-id> down      # Move down one position
sabx queue item move <nzo-id> to 0      # Move to specific position
sabx queue item set <nzo-id> --cat movies   # Change category
sabx queue item set <nzo-id> --script pp.sh # Change script
sabx queue item set <nzo-id> --name "New Name"  # Rename
sabx queue item files <nzo-id>          # List files in NZB
```

A change that SABnzbd refuses exits 1 with its message. Exceptions: `pause` and
`resume` also succeed for an unknown ID. `move` can change the priority of the
item to match its new neighbours.

While SABnzbd fetches an NZB by URL, and in the history if the fetch failed, the
item has the URL as its name. `sabx` shows only the host of that URL, because the
rest can hold the API key of the indexer. The same holds for a URL in a warning
or in a failure message.

### Item file operations
```bash
sabx queue item files <nzo-id>                              # List NZF files
sabx queue item files delete <nzo-id> <nzf-id>              # Delete specific file
sabx queue item files move <nzo-id> --action top --id <nzf-id>     # Move file to top
sabx queue item files move <nzo-id> --action up --id <nzf-id> --size 3  # Move up 3 positions
```

### Queue completion action
```bash
sabx queue complete-action shutdown      # Shutdown PC when done
sabx queue complete-action hibernate     # Hibernate when done
sabx queue complete-action standby       # Standby when done
sabx queue complete-action shutdown-program  # Stop SABnzbd when done
sabx queue complete-action none          # Clear completion action
```

## History Commands

```bash
sabx history list                 # Newest entries (10 by default; says if there are more)
sabx history list --limit 50      # More items
sabx history list --failed        # Failed only, with the failure reason
sabx history list --completed     # Completed only
sabx history retry <nzo-id>       # Retry failed download
sabx history retry --all          # Retry all failed
sabx history delete <nzo-id>      # Remove from the visible history; SABnzbd archives it
sabx history delete --all         # Remove all completed and failed items
sabx history delete --failed      # Remove only failed items
sabx history delete <nzo-id> --permanent  # Delete for good, also from the archive
sabx history delete --all --permanent     # Same for all completed and failed items
sabx history mark-completed <nzo-id>  # Mark as completed
```

`delete` and `mark-completed` exit 1 for an unknown ID, but still change the
other IDs. An archived entry keeps its full source URL, which can hold the API
key of the indexer.

## Status & Diagnostics

```bash
sabx status                       # Basic status
sabx status --full                # Full status with details
sabx status --performance         # Include performance metrics
sabx status --full --performance  # Everything
sabx status orphans list          # List orphaned files
sabx status orphans delete <path> # Delete orphan
sabx status orphans delete-all    # Delete all orphans
sabx status orphans add <path>    # Add orphan to queue
sabx status orphans add-all       # Add all orphans to queue

sabx warnings list                # Runtime warnings
sabx warnings clear               # Clear warnings

sabx logs list                    # Recent log entries
sabx logs list --lines 100        # More lines
sabx logs tail                    # Last entries
sabx logs tail --follow           # Poll for new lines (every 10s; each poll downloads the whole log)

sabx doctor                       # Connectivity & health checks; exits 1 if one fails
```

## Speed Control

```bash
sabx speed status                 # Current speed and limits
sabx speed status --json          # For scripting (limit_kbps is empty for no limit)
sabx speed limit --rate <value>   # Set speed limit
sabx speed limit --rate 50%       # Whole percentage; needs bandwidth_max in SABnzbd
sabx speed limit --rate 800K      # 800 x 1024 bytes per second (K, M, G as in SABnzbd)
sabx speed limit --rate 4MB/s     # 4,000,000 bytes per second
sabx speed limit --rate 4MiB/s    # 4 x 1024 x 1024 bytes per second (same as 4M)
sabx speed limit --rate 10Mbps    # Megabits per second
sabx speed limit --none           # Remove limit
```

## Post-Processing

```bash
sabx postprocess pause            # Pause all post-processing
sabx postprocess resume           # Resume post-processing
sabx postprocess cancel <nzo-id>  # Cancel specific job's PP
```

## Server Management

```bash
sabx server list                  # List news servers
sabx server stats                 # Per-server statistics (all servers)
sabx server test <server-name>    # Test server connectivity
sabx server disconnect            # Disconnect from all servers
sabx server unblock <server-name> # Unblock server
sabx server restart               # Restart SABnzbd
sabx server shutdown              # Shutdown SABnzbd
sabx server repair                # Repair queue
```

## RSS Feeds

```bash
sabx rss list                     # List all feeds
sabx rss add <name> --url <url>   # Add feed
sabx rss add <name> --url <url> --cat tv --priority 1
sabx rss set <name> --set uri=<new-url>
sabx rss set <name> --set enable=0
sabx rss delete <name>            # Delete feed
sabx rss run <name>               # Manually run specific feed
sabx rss run                      # Run all feeds
```

## Categories

```bash
sabx categories list              # List categories
sabx categories add <name>        # Add category
sabx categories add <name> --dir /path --script pp.sh
sabx categories set <name> --set dir=/new/path
sabx categories set <name> --set dir=   # Clear a value
sabx categories delete <name>     # Delete category
```

## Configuration

```bash
sabx config get <section>         # Get config section
sabx config get misc              # General settings
sabx config get servers           # Server configs
sabx config get <section> --key <keyword>  # Get specific key
sabx config set <section> --set key=value   # On/off settings: use 1 or 0

# servers, rss, categories and sorters hold named items: --name is required and
# must be an existing item. sabx cannot add a server.
sabx config set servers --name <item> --set host=news.example.com
sabx config delete servers --name <item>

# sabx cannot change schedules. Read them with:
sabx config get misc --key schedlines

# Special config operations
sabx config rotate-api-key        # Generate new API key
sabx config rotate-nzb-key        # Generate new NZB key
sabx config regenerate-certs      # Regenerate SSL certs
sabx config backup                # Create config backup
sabx config purge-logs            # Purge log files
sabx config reset-default <key>   # Reset to default
sabx config set-pause <minutes>   # Set auto-resume timer
```

SABnzbd can store another value than the one you set, for example the default for
an invalid number. `config set`, `categories` and `rss` then exit 0 but name the
key in the output (`not_stored_as_sent` with `--json`).

## Filesystem & Watched Folders

```bash
sabx browse /                     # Browse SAB server filesystem
sabx browse /downloads --files    # Include files
sabx browse /downloads --json     # JSON output

sabx watched scan                 # Trigger watched folder scan
sabx watched scan --json          # JSON output
```

## Notifications

```bash
sabx notifications test email     # Test email notification
sabx notifications test pushover  # Test Pushover
sabx notifications test apprise   # Test Apprise
sabx notifications test prowl     # Test Prowl
sabx notifications test pushbullet
sabx notifications test desktop   # Desktop notification
sabx notifications test windows   # Windows notification
sabx notifications test script    # Notification script
```

A failed test exits 1, also with `--json`.

## Quota

```bash
sabx quota reset                  # Reset download quota counters
```

## Debug & Development

```bash
sabx debug gc-stats               # Go GC statistics
sabx debug eval-sort "<pattern>" --job "Show.Name"  # Test sort pattern

sabx dump config                  # Export sanitized config
sabx dump state                   # Export current state

sabx translate <key>              # Resolve UI translation key
```

## Scripts

```bash
sabx scripts list                 # Available post-processing scripts
```

## Extensions

```bash
sabx extension list               # List installed extensions
sabx extension install <repo>     # Install from GitHub
sabx extension install avivsinai/sabx-tv-tools
sabx extension remove <name>      # Remove extension
```

## Live Dashboard

```bash
sabx top                          # Interactive Bubble Tea dashboard
```

## Global Options

All commands support:
- `--json` — JSON output for scripting
- `--quiet` — Suppress non-error output
- `--profile <name>` — Use specific profile
- `--base-url <url>` — Override SABnzbd URL
- `--api-key <key>` — Override API key
- `--help` — Command help

## Environment Variables

- `SABX_BASE_URL` — SABnzbd server URL
- `SABX_API_KEY` — API key; bypasses the keyring (prefer keyring, use this when it does not answer)
- `SABX_CONFIG_DIR` — Config directory override
- `SABX_ALLOW_INSECURE_STORE` — Allow file-based credential storage
