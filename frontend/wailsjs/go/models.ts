export namespace config {
	
	export class Settings {
	    Language: string;
	    PollInterval: number;
	    WatchdogTimeout: number;
	    ConnectTimeout: number;
	    TorSocks: string;
	    TorControl: string;
	    StrictHostKeys: boolean;
	    Theme: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Language = source["Language"];
	        this.PollInterval = source["PollInterval"];
	        this.WatchdogTimeout = source["WatchdogTimeout"];
	        this.ConnectTimeout = source["ConnectTimeout"];
	        this.TorSocks = source["TorSocks"];
	        this.TorControl = source["TorControl"];
	        this.StrictHostKeys = source["StrictHostKeys"];
	        this.Theme = source["Theme"];
	    }
	}

}

export namespace desktop {
	
	export class AppInfo {
	    version: string;
	    config_dir: string;
	    settings: config.Settings;
	    routes: inventory.Route[];
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.config_dir = source["config_dir"];
	        this.settings = this.convertValues(source["settings"], config.Settings);
	        this.routes = this.convertValues(source["routes"], inventory.Route);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Assessment {
	    findings: security.Finding[];
	    score: security.Score;
	    priority: security.Finding[];
	    // Go type: time
	    at: any;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Assessment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.findings = this.convertValues(source["findings"], security.Finding);
	        this.score = this.convertValues(source["score"], security.Score);
	        this.priority = this.convertValues(source["priority"], security.Finding);
	        this.at = this.convertValues(source["at"], null);
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CacheReport {
	    servers: number;
	
	    static createFrom(source: any = {}) {
	        return new CacheReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.servers = source["servers"];
	    }
	}
	export class DiagnoseStep {
	    name: string;
	    ok: boolean;
	    skipped: boolean;
	    error?: string;
	    detail?: string;
	    took_ms: number;
	
	    static createFrom(source: any = {}) {
	        return new DiagnoseStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ok = source["ok"];
	        this.skipped = source["skipped"];
	        this.error = source["error"];
	        this.detail = source["detail"];
	        this.took_ms = source["took_ms"];
	    }
	}
	export class FileEntry {
	    name: string;
	    path: string;
	    size: number;
	    is_dir: boolean;
	    is_link: boolean;
	    perms: string;
	    owner: string;
	    group: string;
	    // Go type: time
	    mod_time: any;
	
	    static createFrom(source: any = {}) {
	        return new FileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.size = source["size"];
	        this.is_dir = source["is_dir"];
	        this.is_link = source["is_link"];
	        this.perms = source["perms"];
	        this.owner = source["owner"];
	        this.group = source["group"];
	        this.mod_time = this.convertValues(source["mod_time"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DirListing {
	    path: string;
	    parent: string;
	    home: string;
	    entries: FileEntry[];
	
	    static createFrom(source: any = {}) {
	        return new DirListing(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.parent = source["parent"];
	        this.home = source["home"];
	        this.entries = this.convertValues(source["entries"], FileEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DirSizeResult {
	    bytes: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DirSizeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bytes = source["bytes"];
	        this.partial = source["partial"];
	    }
	}
	export class DirUsage {
	    path: string;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new DirUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.bytes = source["bytes"];
	    }
	}
	export class DiskUsage {
	    path: string;
	    total: number;
	    entries: DirUsage[];
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DiskUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.total = source["total"];
	        this.entries = this.convertValues(source["entries"], DirUsage);
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DockerContainer {
	    id: string;
	    name: string;
	    image: string;
	    state: string;
	    status: string;
	    ports?: string;
	    created?: string;
	    cpu?: string;
	    mem?: string;
	    mem_pct?: string;
	
	    static createFrom(source: any = {}) {
	        return new DockerContainer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.image = source["image"];
	        this.state = source["state"];
	        this.status = source["status"];
	        this.ports = source["ports"];
	        this.created = source["created"];
	        this.cpu = source["cpu"];
	        this.mem = source["mem"];
	        this.mem_pct = source["mem_pct"];
	    }
	}
	export class DockerImage {
	    repo: string;
	    tag: string;
	    id: string;
	    size: string;
	    created: string;
	
	    static createFrom(source: any = {}) {
	        return new DockerImage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.tag = source["tag"];
	        this.id = source["id"];
	        this.size = source["size"];
	        this.created = source["created"];
	    }
	}
	export class DockerView {
	    available: boolean;
	    version?: string;
	    error?: string;
	    running: number;
	    containers: DockerContainer[];
	    images: DockerImage[];
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new DockerView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.version = source["version"];
	        this.error = source["error"];
	        this.running = source["running"];
	        this.containers = this.convertValues(source["containers"], DockerContainer);
	        this.images = this.convertValues(source["images"], DockerImage);
	        this.at = this.convertValues(source["at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileContent {
	    path: string;
	    text: string;
	    size: number;
	    truncated: boolean;
	    binary: boolean;
	    perms: string;
	
	    static createFrom(source: any = {}) {
	        return new FileContent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.text = source["text"];
	        this.size = source["size"];
	        this.truncated = source["truncated"];
	        this.binary = source["binary"];
	        this.perms = source["perms"];
	    }
	}
	
	export class HopView {
	    kind: string;
	    label: string;
	    addr?: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new HopView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.label = source["label"];
	        this.addr = source["addr"];
	        this.note = source["note"];
	    }
	}
	export class PlanStepView {
	    id: string;
	    name: string;
	    status: string;
	    command: string;
	    reason: string;
	    error?: string;
	    danger: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlanStepView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.command = source["command"];
	        this.reason = source["reason"];
	        this.error = source["error"];
	        this.danger = source["danger"];
	    }
	}
	export class PlanView {
	    playbook_id: string;
	    steps: PlanStepView[];
	    diffs: playbook.FileDiff[];
	    warnings: string[];
	    blockers: string[];
	    watchdog: string;
	    no_changes: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlanView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.playbook_id = source["playbook_id"];
	        this.steps = this.convertValues(source["steps"], PlanStepView);
	        this.diffs = this.convertValues(source["diffs"], playbook.FileDiff);
	        this.warnings = source["warnings"];
	        this.blockers = source["blockers"];
	        this.watchdog = source["watchdog"];
	        this.no_changes = source["no_changes"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StepView {
	    id: string;
	    name: string;
	    danger: boolean;
	    stage: boolean;
	
	    static createFrom(source: any = {}) {
	        return new StepView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.danger = source["danger"];
	        this.stage = source["stage"];
	    }
	}
	export class PlaybookView {
	    id: string;
	    title: string;
	    description: string;
	    explain: playbook.Explain;
	    version: string;
	    category: string;
	    distros: string[];
	    danger: boolean;
	    requires: string[];
	    files: string[];
	    vars: Record<string, string>;
	    form: playbook.FormField[];
	    steps: StepView[];
	    builtin: boolean;
	    source: string;
	    applicable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlaybookView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.explain = this.convertValues(source["explain"], playbook.Explain);
	        this.version = source["version"];
	        this.category = source["category"];
	        this.distros = source["distros"];
	        this.danger = source["danger"];
	        this.requires = source["requires"];
	        this.files = source["files"];
	        this.vars = source["vars"];
	        this.form = this.convertValues(source["form"], playbook.FormField);
	        this.steps = this.convertValues(source["steps"], StepView);
	        this.builtin = source["builtin"];
	        this.source = source["source"];
	        this.applicable = source["applicable"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PluginView {
	    id: string;
	    title: string;
	    description: string;
	    explain: playbook.Explain;
	    remove_id?: string;
	    installed?: boolean;
	    danger: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PluginView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.explain = this.convertValues(source["explain"], playbook.Explain);
	        this.remove_id = source["remove_id"];
	        this.installed = source["installed"];
	        this.danger = source["danger"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ReportResult {
	    markdown: string;
	    json: string;
	    preview: string;
	
	    static createFrom(source: any = {}) {
	        return new ReportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.markdown = source["markdown"];
	        this.json = source["json"];
	        this.preview = source["preview"];
	    }
	}
	export class RouteInfo {
	    server_id: string;
	    kind: string;
	    hops: HopView[];
	    local_ip?: string;
	    local_err?: string;
	    exit_ip?: string;
	    is_tor?: boolean;
	    exit_err?: string;
	    seen_ip?: string;
	    seen_err?: string;
	    leak: boolean;
	    // Go type: time
	    checked_at: any;
	
	    static createFrom(source: any = {}) {
	        return new RouteInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server_id = source["server_id"];
	        this.kind = source["kind"];
	        this.hops = this.convertValues(source["hops"], HopView);
	        this.local_ip = source["local_ip"];
	        this.local_err = source["local_err"];
	        this.exit_ip = source["exit_ip"];
	        this.is_tor = source["is_tor"];
	        this.exit_err = source["exit_err"];
	        this.seen_ip = source["seen_ip"];
	        this.seen_err = source["seen_err"];
	        this.leak = source["leak"];
	        this.checked_at = this.convertValues(source["checked_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunView {
	    id: string;
	    server_id: string;
	    playbook_id: string;
	    dir: string;
	    watchdog: string;
	    // Go type: time
	    deadline?: any;
	    confirmed: boolean;
	    rolled_back: boolean;
	    steps: PlanStepView[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new RunView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.server_id = source["server_id"];
	        this.playbook_id = source["playbook_id"];
	        this.dir = source["dir"];
	        this.watchdog = source["watchdog"];
	        this.deadline = this.convertValues(source["deadline"], null);
	        this.confirmed = source["confirmed"];
	        this.rolled_back = source["rolled_back"];
	        this.steps = this.convertValues(source["steps"], PlanStepView);
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SaveResult {
	    backup?: string;
	    check?: string;
	    check_ok?: boolean;
	    check_output?: string;
	    restored?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.backup = source["backup"];
	        this.check = source["check"];
	        this.check_ok = source["check_ok"];
	        this.check_output = source["check_output"];
	        this.restored = source["restored"];
	    }
	}
	export class SearchResult {
	    entries: FileEntry[];
	    truncated: boolean;
	    timed_out: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.entries = this.convertValues(source["entries"], FileEntry);
	        this.truncated = source["truncated"];
	        this.timed_out = source["timed_out"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ServerView {
	    ID: string;
	    Name: string;
	    Host: string;
	    Port: number;
	    User: string;
	    Route: string;
	    Group: string;
	    Tags: string[];
	    Notes: string;
	    Fav: boolean;
	    KeyFile: string;
	    UseAgent: boolean;
	    AskPassword: boolean;
	    HostKey: string;
	    SavedSecrets: string[];
	    Env?: inventory.Environment;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    LastSeen: any;
	    LastScore: number;
	    route_kind: string;
	    route_string: string;
	    uses_tor: boolean;
	    state: string;
	    error?: string;
	    snapshot?: stats.Snapshot;
	    score?: security.Score;
	    auth_method?: string;
	    fingerprint?: string;
	    // Go type: time
	    connected_at?: any;
	    route_info?: RouteInfo;
	    key_changed?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ServerView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Name = source["Name"];
	        this.Host = source["Host"];
	        this.Port = source["Port"];
	        this.User = source["User"];
	        this.Route = source["Route"];
	        this.Group = source["Group"];
	        this.Tags = source["Tags"];
	        this.Notes = source["Notes"];
	        this.Fav = source["Fav"];
	        this.KeyFile = source["KeyFile"];
	        this.UseAgent = source["UseAgent"];
	        this.AskPassword = source["AskPassword"];
	        this.HostKey = source["HostKey"];
	        this.SavedSecrets = source["SavedSecrets"];
	        this.Env = this.convertValues(source["Env"], inventory.Environment);
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.LastSeen = this.convertValues(source["LastSeen"], null);
	        this.LastScore = source["LastScore"];
	        this.route_kind = source["route_kind"];
	        this.route_string = source["route_string"];
	        this.uses_tor = source["uses_tor"];
	        this.state = source["state"];
	        this.error = source["error"];
	        this.snapshot = this.convertValues(source["snapshot"], stats.Snapshot);
	        this.score = this.convertValues(source["score"], security.Score);
	        this.auth_method = source["auth_method"];
	        this.fingerprint = source["fingerprint"];
	        this.connected_at = this.convertValues(source["connected_at"], null);
	        this.route_info = this.convertValues(source["route_info"], RouteInfo);
	        this.key_changed = source["key_changed"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace inventory {
	
	export class Environment {
	    Distro: string;
	    Version: string;
	    PrettyName: string;
	    Kernel: string;
	    Arch: string;
	    PkgManager: string;
	    Init: string;
	    Firewall: string;
	    Fail2ban: boolean;
	    Docker: boolean;
	    Sudo: boolean;
	    IsRoot: boolean;
	    SSHPort: number;
	    HasAt: boolean;
	    // Go type: time
	    CheckedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Environment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Distro = source["Distro"];
	        this.Version = source["Version"];
	        this.PrettyName = source["PrettyName"];
	        this.Kernel = source["Kernel"];
	        this.Arch = source["Arch"];
	        this.PkgManager = source["PkgManager"];
	        this.Init = source["Init"];
	        this.Firewall = source["Firewall"];
	        this.Fail2ban = source["Fail2ban"];
	        this.Docker = source["Docker"];
	        this.Sudo = source["Sudo"];
	        this.IsRoot = source["IsRoot"];
	        this.SSHPort = source["SSHPort"];
	        this.HasAt = source["HasAt"];
	        this.CheckedAt = this.convertValues(source["CheckedAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Hop {
	    Kind: string;
	    Addr: string;
	    User: string;
	    PasswordEnv: string;
	    KeyFile: string;
	    Isolate: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Hop(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Kind = source["Kind"];
	        this.Addr = source["Addr"];
	        this.User = source["User"];
	        this.PasswordEnv = source["PasswordEnv"];
	        this.KeyFile = source["KeyFile"];
	        this.Isolate = source["Isolate"];
	    }
	}
	export class Route {
	    Name: string;
	    Hops: Hop[];
	
	    static createFrom(source: any = {}) {
	        return new Route(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.Hops = this.convertValues(source["Hops"], Hop);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Server {
	    ID: string;
	    Name: string;
	    Host: string;
	    Port: number;
	    User: string;
	    Route: string;
	    Group: string;
	    Tags: string[];
	    Notes: string;
	    Fav: boolean;
	    KeyFile: string;
	    UseAgent: boolean;
	    AskPassword: boolean;
	    HostKey: string;
	    SavedSecrets: string[];
	    Env?: Environment;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    LastSeen: any;
	    LastScore: number;
	
	    static createFrom(source: any = {}) {
	        return new Server(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Name = source["Name"];
	        this.Host = source["Host"];
	        this.Port = source["Port"];
	        this.User = source["User"];
	        this.Route = source["Route"];
	        this.Group = source["Group"];
	        this.Tags = source["Tags"];
	        this.Notes = source["Notes"];
	        this.Fav = source["Fav"];
	        this.KeyFile = source["KeyFile"];
	        this.UseAgent = source["UseAgent"];
	        this.AskPassword = source["AskPassword"];
	        this.HostKey = source["HostKey"];
	        this.SavedSecrets = source["SavedSecrets"];
	        this.Env = this.convertValues(source["Env"], Environment);
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.LastSeen = this.convertValues(source["LastSeen"], null);
	        this.LastScore = source["LastScore"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace journal {
	
	export class Entry {
	    // Go type: time
	    time: any;
	    server: string;
	    server_id: string;
	    playbook?: string;
	    run_id?: string;
	    event: string;
	    detail?: string;
	    route?: string;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = this.convertValues(source["time"], null);
	        this.server = source["server"];
	        this.server_id = source["server_id"];
	        this.playbook = source["playbook"];
	        this.run_id = source["run_id"];
	        this.event = source["event"];
	        this.detail = source["detail"];
	        this.route = source["route"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace playbook {
	
	export class Explain {
	    what?: string;
	    why?: string;
	    changes?: string;
	    risk?: string;
	
	    static createFrom(source: any = {}) {
	        return new Explain(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.what = source["what"];
	        this.why = source["why"];
	        this.changes = source["changes"];
	        this.risk = source["risk"];
	    }
	}
	export class FileDiff {
	    Path: string;
	    Diff: string;
	    Created: boolean;
	    Changed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FileDiff(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Path = source["Path"];
	        this.Diff = source["Diff"];
	        this.Created = source["Created"];
	        this.Changed = source["Changed"];
	    }
	}
	export class FormOption {
	    value: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new FormOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.label = source["label"];
	    }
	}
	export class FormField {
	    var: string;
	    label: string;
	    hint?: string;
	    placeholder?: string;
	    options?: FormOption[];
	    secret?: boolean;
	    pattern?: string;
	    error?: string;
	    required?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FormField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.var = source["var"];
	        this.label = source["label"];
	        this.hint = source["hint"];
	        this.placeholder = source["placeholder"];
	        this.options = this.convertValues(source["options"], FormOption);
	        this.secret = source["secret"];
	        this.pattern = source["pattern"];
	        this.error = source["error"];
	        this.required = source["required"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PendingRun {
	    ID: string;
	    Dir: string;
	    Playbook: string;
	    Started: string;
	    Status: string;
	
	    static createFrom(source: any = {}) {
	        return new PendingRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Dir = source["Dir"];
	        this.Playbook = source["Playbook"];
	        this.Started = source["Started"];
	        this.Status = source["Status"];
	    }
	}

}

export namespace security {
	
	export class CheckExplain {
	    what: string;
	    why: string;
	    how: string;
	
	    static createFrom(source: any = {}) {
	        return new CheckExplain(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.what = source["what"];
	        this.why = source["why"];
	        this.how = source["how"];
	    }
	}
	export class Check {
	    id: string;
	    title: string;
	    category: string;
	    severity: string;
	    weight: number;
	    fix?: string;
	    advice: string;
	    explain: CheckExplain;
	
	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.category = source["category"];
	        this.severity = source["severity"];
	        this.weight = source["weight"];
	        this.fix = source["fix"];
	        this.advice = source["advice"];
	        this.explain = this.convertValues(source["explain"], CheckExplain);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Finding {
	    check: Check;
	    status: string;
	    evidence: string;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new Finding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.check = this.convertValues(source["check"], Check);
	        this.status = source["status"];
	        this.evidence = source["evidence"];
	        this.detail = source["detail"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Score {
	    total: number;
	    by_category: Record<string, number>;
	    passed: number;
	    failed: number;
	    warned: number;
	    unknown: number;
	    info: number;
	
	    static createFrom(source: any = {}) {
	        return new Score(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.by_category = source["by_category"];
	        this.passed = source["passed"];
	        this.failed = source["failed"];
	        this.warned = source["warned"];
	        this.unknown = source["unknown"];
	        this.info = source["info"];
	    }
	}

}

export namespace stats {
	
	export class CPUStat {
	    Pct: number;
	    PerCore: number[];
	
	    static createFrom(source: any = {}) {
	        return new CPUStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Pct = source["Pct"];
	        this.PerCore = source["PerCore"];
	    }
	}
	export class Container {
	    Name: string;
	    Image: string;
	    Status: string;
	
	    static createFrom(source: any = {}) {
	        return new Container(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.Image = source["Image"];
	        this.Status = source["Status"];
	    }
	}
	export class Disk {
	    Mount: string;
	    FS: string;
	    Size: number;
	    Used: number;
	    Avail: number;
	    UsePct: number;
	    InodePct: number;
	
	    static createFrom(source: any = {}) {
	        return new Disk(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Mount = source["Mount"];
	        this.FS = source["FS"];
	        this.Size = source["Size"];
	        this.Used = source["Used"];
	        this.Avail = source["Avail"];
	        this.UsePct = source["UsePct"];
	        this.InodePct = source["InodePct"];
	    }
	}
	export class Fail2banStat {
	    Available: boolean;
	    Banned: number;
	    TotalBanned: number;
	    Failed: number;
	    IPs: string[];
	
	    static createFrom(source: any = {}) {
	        return new Fail2banStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Available = source["Available"];
	        this.Banned = source["Banned"];
	        this.TotalBanned = source["TotalBanned"];
	        this.Failed = source["Failed"];
	        this.IPs = source["IPs"];
	    }
	}
	export class History {
	    CPU: number[];
	    Mem: number[];
	    RxRate: number[];
	    TxRate: number[];
	    Load1: number[];
	    Times: time.Time[];
	
	    static createFrom(source: any = {}) {
	        return new History(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.CPU = source["CPU"];
	        this.Mem = source["Mem"];
	        this.RxRate = source["RxRate"];
	        this.TxRate = source["TxRate"];
	        this.Load1 = source["Load1"];
	        this.Times = this.convertValues(source["Times"], time.Time);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Iface {
	    Name: string;
	    RxBytes: number;
	    TxBytes: number;
	    RxErr: number;
	    TxErr: number;
	    RxDrop: number;
	    TxDrop: number;
	    RxRate: number;
	    TxRate: number;
	
	    static createFrom(source: any = {}) {
	        return new Iface(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.RxBytes = source["RxBytes"];
	        this.TxBytes = source["TxBytes"];
	        this.RxErr = source["RxErr"];
	        this.TxErr = source["TxErr"];
	        this.RxDrop = source["RxDrop"];
	        this.TxDrop = source["TxDrop"];
	        this.RxRate = source["RxRate"];
	        this.TxRate = source["TxRate"];
	    }
	}
	export class Login {
	    User: string;
	    TTY: string;
	    From: string;
	    When: string;
	    Still: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Login(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.User = source["User"];
	        this.TTY = source["TTY"];
	        this.From = source["From"];
	        this.When = source["When"];
	        this.Still = source["Still"];
	    }
	}
	export class MemStat {
	    Total: number;
	    Used: number;
	    Free: number;
	    Available: number;
	    Cached: number;
	    Buffers: number;
	    SwapTotal: number;
	    SwapUsed: number;
	    UsedPct: number;
	    SwapPct: number;
	
	    static createFrom(source: any = {}) {
	        return new MemStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Total = source["Total"];
	        this.Used = source["Used"];
	        this.Free = source["Free"];
	        this.Available = source["Available"];
	        this.Cached = source["Cached"];
	        this.Buffers = source["Buffers"];
	        this.SwapTotal = source["SwapTotal"];
	        this.SwapUsed = source["SwapUsed"];
	        this.UsedPct = source["UsedPct"];
	        this.SwapPct = source["SwapPct"];
	    }
	}
	export class Port {
	    Proto: string;
	    Addr: string;
	    Port: number;
	    Process: string;
	    PID: number;
	
	    static createFrom(source: any = {}) {
	        return new Port(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Proto = source["Proto"];
	        this.Addr = source["Addr"];
	        this.Port = source["Port"];
	        this.Process = source["Process"];
	        this.PID = source["PID"];
	    }
	}
	export class Proc {
	    PID: number;
	    User: string;
	    CPU: number;
	    Mem: number;
	    Cmd: string;
	
	    static createFrom(source: any = {}) {
	        return new Proc(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.PID = source["PID"];
	        this.User = source["User"];
	        this.CPU = source["CPU"];
	        this.Mem = source["Mem"];
	        this.Cmd = source["Cmd"];
	    }
	}
	export class Session {
	    User: string;
	    TTY: string;
	    From: string;
	    Since: string;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.User = source["User"];
	        this.TTY = source["TTY"];
	        this.From = source["From"];
	        this.Since = source["Since"];
	    }
	}
	export class UpdateStat {
	    Total: number;
	    Security: number;
	
	    static createFrom(source: any = {}) {
	        return new UpdateStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Total = source["Total"];
	        this.Security = source["Security"];
	    }
	}
	export class Unit {
	    Name: string;
	    Load: string;
	    Active: string;
	    Sub: string;
	    Desc: string;
	
	    static createFrom(source: any = {}) {
	        return new Unit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.Load = source["Load"];
	        this.Active = source["Active"];
	        this.Sub = source["Sub"];
	        this.Desc = source["Desc"];
	    }
	}
	export class Snapshot {
	    // Go type: time
	    Time: any;
	    // Go type: time
	    ServerTime: any;
	    Hostname: string;
	    Uptime: number;
	    Load: number[];
	    NCPU: number;
	    CPU: CPUStat;
	    Mem: MemStat;
	    Disks: Disk[];
	    Ifaces: Iface[];
	    Conns: number;
	    Listening: Port[];
	    TopCPU: Proc[];
	    TopMem: Proc[];
	    FailedUnits: Unit[];
	    Containers: Container[];
	    Logins: Login[];
	    Sessions: Session[];
	    Fail2ban: Fail2banStat;
	    Updates: UpdateStat;
	    RebootRequired: boolean;
	    TempC?: number;
	    Kernel: string;
	    TZ: string;
	    SSHFailed24h: number;
	    Warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Time = this.convertValues(source["Time"], null);
	        this.ServerTime = this.convertValues(source["ServerTime"], null);
	        this.Hostname = source["Hostname"];
	        this.Uptime = source["Uptime"];
	        this.Load = source["Load"];
	        this.NCPU = source["NCPU"];
	        this.CPU = this.convertValues(source["CPU"], CPUStat);
	        this.Mem = this.convertValues(source["Mem"], MemStat);
	        this.Disks = this.convertValues(source["Disks"], Disk);
	        this.Ifaces = this.convertValues(source["Ifaces"], Iface);
	        this.Conns = source["Conns"];
	        this.Listening = this.convertValues(source["Listening"], Port);
	        this.TopCPU = this.convertValues(source["TopCPU"], Proc);
	        this.TopMem = this.convertValues(source["TopMem"], Proc);
	        this.FailedUnits = this.convertValues(source["FailedUnits"], Unit);
	        this.Containers = this.convertValues(source["Containers"], Container);
	        this.Logins = this.convertValues(source["Logins"], Login);
	        this.Sessions = this.convertValues(source["Sessions"], Session);
	        this.Fail2ban = this.convertValues(source["Fail2ban"], Fail2banStat);
	        this.Updates = this.convertValues(source["Updates"], UpdateStat);
	        this.RebootRequired = source["RebootRequired"];
	        this.TempC = source["TempC"];
	        this.Kernel = source["Kernel"];
	        this.TZ = source["TZ"];
	        this.SSHFailed24h = source["SSHFailed24h"];
	        this.Warnings = source["Warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace transport {
	
	export class Step {
	    Name: string;
	    OK: boolean;
	    Skipped: boolean;
	    Err: any;
	    Took: number;
	    Detail: string;
	
	    static createFrom(source: any = {}) {
	        return new Step(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.OK = source["OK"];
	        this.Skipped = source["Skipped"];
	        this.Err = source["Err"];
	        this.Took = source["Took"];
	        this.Detail = source["Detail"];
	    }
	}

}

