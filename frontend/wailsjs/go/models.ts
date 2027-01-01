export namespace config {
	
	export class Settings {
	    Language: string;
	    PollInterval: number;
	    WatchdogTimeout: number;
	    ConnectTimeout: number;
	    TorSocks: string;
	    TorControl: string;
	    TorBridges: string;
	    TorBridgeLines: string;
	    StrictHostKeys: boolean;
	    TorOnly: boolean;
	    Theme: string;
	    SetupDone: boolean;
	    NoUpdateCheck: boolean;
	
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
	        this.TorBridges = source["TorBridges"];
	        this.TorBridgeLines = source["TorBridgeLines"];
	        this.StrictHostKeys = source["StrictHostKeys"];
	        this.TorOnly = source["TorOnly"];
	        this.Theme = source["Theme"];
	        this.SetupDone = source["SetupDone"];
	        this.NoUpdateCheck = source["NoUpdateCheck"];
	    }
	}

}

export namespace desktop {
	
	export class AppInfo {
	    version: string;
	    config_dir: string;
	    settings: config.Settings;
	    routes: inventory.Route[];
	    own_tor: boolean;
	    can_update: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.config_dir = source["config_dir"];
	        this.settings = this.convertValues(source["settings"], config.Settings);
	        this.routes = this.convertValues(source["routes"], inventory.Route);
	        this.own_tor = source["own_tor"];
	        this.can_update = source["can_update"];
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
	export class AuthKey {
	    user: string;
	    file: string;
	    line: number;
	    type: string;
	    bits?: number;
	    fp: string;
	    comment: string;
	    options?: string;
	    weak?: string;
	    bastion: boolean;
	    local?: string;
	    // Go type: time
	    last_use?: any;
	
	    static createFrom(source: any = {}) {
	        return new AuthKey(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.user = source["user"];
	        this.file = source["file"];
	        this.line = source["line"];
	        this.type = source["type"];
	        this.bits = source["bits"];
	        this.fp = source["fp"];
	        this.comment = source["comment"];
	        this.options = source["options"];
	        this.weak = source["weak"];
	        this.bastion = source["bastion"];
	        this.local = source["local"];
	        this.last_use = this.convertValues(source["last_use"], null);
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
	export class BannedIP {
	    ip: string;
	    // Go type: time
	    until?: any;
	    you?: string;
	
	    static createFrom(source: any = {}) {
	        return new BannedIP(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ip = source["ip"];
	        this.until = this.convertValues(source["until"], null);
	        this.you = source["you"];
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
	export class Jail {
	    name: string;
	    banned: BannedIP[];
	    total_banned: number;
	    failed: number;
	    total_failed: number;
	    ignore: string[];
	    ban_time?: string;
	
	    static createFrom(source: any = {}) {
	        return new Jail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.banned = this.convertValues(source["banned"], BannedIP);
	        this.total_banned = source["total_banned"];
	        this.failed = source["failed"];
	        this.total_failed = source["total_failed"];
	        this.ignore = source["ignore"];
	        this.ban_time = source["ban_time"];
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
	export class BansView {
	    installed: boolean;
	    running: boolean;
	    error?: string;
	    jails: Jail[];
	    seen_ip?: string;
	    via_tor: boolean;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new BansView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.running = source["running"];
	        this.error = source["error"];
	        this.jails = this.convertValues(source["jails"], Jail);
	        this.seen_ip = source["seen_ip"];
	        this.via_tor = source["via_tor"];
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
	export class CleanupImage {
	    id: string;
	    refs: string[];
	    bytes: number;
	    created: string;
	    hold?: string;
	
	    static createFrom(source: any = {}) {
	        return new CleanupImage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.refs = source["refs"];
	        this.bytes = source["bytes"];
	        this.created = source["created"];
	        this.hold = source["hold"];
	    }
	}
	export class CleanupRepo {
	    repo: string;
	    kept: string[];
	    remove: string[];
	    untagged: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new CleanupRepo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.kept = source["kept"];
	        this.remove = source["remove"];
	        this.untagged = source["untagged"];
	        this.bytes = source["bytes"];
	    }
	}
	export class CleanupPlan {
	    keep: number;
	    repos: CleanupRepo[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.keep = source["keep"];
	        this.repos = this.convertValues(source["repos"], CleanupRepo);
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
	export class CleanupRegistry {
	    container: string;
	    total: number;
	    garbage: number;
	    plans: CleanupPlan[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupRegistry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.container = source["container"];
	        this.total = source["total"];
	        this.garbage = source["garbage"];
	        this.plans = this.convertValues(source["plans"], CleanupPlan);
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
	export class CleanupRepoPick {
	    repo: string;
	    tags: string[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupRepoPick(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.tags = source["tags"];
	    }
	}
	export class CleanupRegistryPick {
	    container: string;
	    repos: CleanupRepoPick[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupRegistryPick(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.container = source["container"];
	        this.repos = this.convertValues(source["repos"], CleanupRepoPick);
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
	
	
	export class CleanupRequest {
	    images: string[];
	    cache: boolean;
	    keep: number;
	    registries: CleanupRegistryPick[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.images = source["images"];
	        this.cache = source["cache"];
	        this.keep = source["keep"];
	        this.registries = this.convertValues(source["registries"], CleanupRegistryPick);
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
	export class CleanupResult {
	    freed: number;
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.freed = source["freed"];
	        this.errors = source["errors"];
	    }
	}
	export class CleanupView {
	    busy: boolean;
	    images: CleanupImage[];
	    images_err: boolean;
	    cache: number;
	    registries: CleanupRegistry[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.busy = source["busy"];
	        this.images = this.convertValues(source["images"], CleanupImage);
	        this.images_err = source["images_err"];
	        this.cache = source["cache"];
	        this.registries = this.convertValues(source["registries"], CleanupRegistry);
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
	export class CompFinding {
	    key: string;
	    level: string;
	    title: string;
	    detail?: string;
	    advice?: string;
	    path?: string;
	    new: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CompFinding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.level = source["level"];
	        this.title = source["title"];
	        this.detail = source["detail"];
	        this.advice = source["advice"];
	        this.path = source["path"];
	        this.new = source["new"];
	    }
	}
	export class CompSection {
	    id: string;
	    title: string;
	    what: string;
	    why: string;
	    do: string;
	    level: string;
	    summary: string;
	    note?: string;
	    findings: CompFinding[];
	
	    static createFrom(source: any = {}) {
	        return new CompSection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.what = source["what"];
	        this.why = source["why"];
	        this.do = source["do"];
	        this.level = source["level"];
	        this.summary = source["summary"];
	        this.note = source["note"];
	        this.findings = this.convertValues(source["findings"], CompFinding);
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
	export class CompromiseView {
	    // Go type: time
	    at: any;
	    extended: boolean;
	    first: boolean;
	    root: boolean;
	    level: string;
	    verdict: string;
	    sections: CompSection[];
	
	    static createFrom(source: any = {}) {
	        return new CompromiseView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = this.convertValues(source["at"], null);
	        this.extended = source["extended"];
	        this.first = source["first"];
	        this.root = source["root"];
	        this.level = source["level"];
	        this.verdict = source["verdict"];
	        this.sections = this.convertValues(source["sections"], CompSection);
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
	export class CoolifyDeployLog {
	    status: string;
	    log: string;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyDeployLog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.log = source["log"];
	    }
	}
	export class CoolifyDeployment {
	    uuid: string;
	    app: string;
	    status: string;
	    commit?: string;
	    started?: string;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyDeployment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uuid = source["uuid"];
	        this.app = source["app"];
	        this.status = source["status"];
	        this.commit = source["commit"];
	        this.started = source["started"];
	    }
	}
	export class CoolifyKey {
	    uuid: string;
	    public: string;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyKey(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uuid = source["uuid"];
	        this.public = source["public"];
	    }
	}
	export class CoolifyLimits {
	    can: boolean;
	    why?: string;
	    memory?: string;
	    swap?: string;
	    cpus?: string;
	    same: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyLimits(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.can = source["can"];
	        this.why = source["why"];
	        this.memory = source["memory"];
	        this.swap = source["swap"];
	        this.cpus = source["cpus"];
	        this.same = source["same"];
	    }
	}
	export class CoolifyReply {
	    code: number;
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.body = source["body"];
	    }
	}
	export class CoolifyResource {
	    kind: string;
	    uuid: string;
	    name: string;
	    state: string;
	    health?: string;
	    status?: string;
	    url?: string;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyResource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.uuid = source["uuid"];
	        this.name = source["name"];
	        this.state = source["state"];
	        this.health = source["health"];
	        this.status = source["status"];
	        this.url = source["url"];
	        this.detail = source["detail"];
	    }
	}
	export class CoolifyTemplate {
	    key: string;
	    slogan?: string;
	    category?: string;
	    docs?: string;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyTemplate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.slogan = source["slogan"];
	        this.category = source["category"];
	        this.docs = source["docs"];
	    }
	}
	export class CoolifyView {
	    installed: boolean;
	    has_token: boolean;
	    full_token: boolean;
	    ok: boolean;
	    problem?: string;
	    error?: string;
	    version?: string;
	    resources: CoolifyResource[];
	    deployments: CoolifyDeployment[];
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new CoolifyView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.has_token = source["has_token"];
	        this.full_token = source["full_token"];
	        this.ok = source["ok"];
	        this.problem = source["problem"];
	        this.error = source["error"];
	        this.version = source["version"];
	        this.resources = this.convertValues(source["resources"], CoolifyResource);
	        this.deployments = this.convertValues(source["deployments"], CoolifyDeployment);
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
	export class CryptBackup {
	    kind: string;
	    password: string;
	    time: string;
	    endpoint: string;
	    bucket: string;
	    key_id: string;
	    secret: string;
	    region: string;
	    host: string;
	    port: number;
	    user: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new CryptBackup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.password = source["password"];
	        this.time = source["time"];
	        this.endpoint = source["endpoint"];
	        this.bucket = source["bucket"];
	        this.key_id = source["key_id"];
	        this.secret = source["secret"];
	        this.region = source["region"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.user = source["user"];
	        this.path = source["path"];
	    }
	}
	export class CryptCopy {
	    id: string;
	    // Go type: time
	    time: any;
	    paths: string[];
	
	    static createFrom(source: any = {}) {
	        return new CryptCopy(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.time = this.convertValues(source["time"], null);
	        this.paths = source["paths"];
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
	export class CryptDir {
	    path: string;
	    size_kb: number;
	    problem?: string;
	    owner?: string;
	
	    static createFrom(source: any = {}) {
	        return new CryptDir(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.size_kb = source["size_kb"];
	        this.problem = source["problem"];
	        this.owner = source["owner"];
	    }
	}
	export class CryptJob {
	    state: string;
	    kind: string;
	    lines: string[];
	
	    static createFrom(source: any = {}) {
	        return new CryptJob(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.kind = source["kind"];
	        this.lines = source["lines"];
	    }
	}
	export class CryptSwap {
	    path: string;
	    size_kb: number;
	    used_kb: number;
	    encrypted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CryptSwap(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.size_kb = source["size_kb"];
	        this.used_kb = source["used_kb"];
	        this.encrypted = source["encrypted"];
	    }
	}
	export class CryptSite {
	    id: string;
	    name: string;
	    containers: string[];
	    running: boolean;
	    dirs: CryptDir[];
	    size_kb: number;
	    inside: boolean;
	    problem?: string;
	
	    static createFrom(source: any = {}) {
	        return new CryptSite(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.containers = source["containers"];
	        this.running = source["running"];
	        this.dirs = this.convertValues(source["dirs"], CryptDir);
	        this.size_kb = source["size_kb"];
	        this.inside = source["inside"];
	        this.problem = source["problem"];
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
	export class CryptInfo {
	    state: string;
	    phase: string;
	    problem?: string;
	    mode: string;
	    dirs: CryptDir[];
	    outside: CryptDir[];
	    sites: CryptSite[];
	    docker: boolean;
	    docker_state: string;
	    live_restore: boolean;
	    auto_reboot: boolean;
	    plain: boolean;
	    missing: string[];
	    files: number;
	    mem_kb: number;
	    free_kb: number;
	    image_kb: number;
	    used_kb: number;
	    vault_free_kb: number;
	    expect_kb: number;
	    swap: CryptSwap[];
	    swap_mode: string;
	    backup: boolean;
	    backup_time: string;
	    backup_where: string;
	    backup_ok: number;
	    job: CryptJob;
	    backup_job: CryptJob;
	    remembered: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CryptInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.phase = source["phase"];
	        this.problem = source["problem"];
	        this.mode = source["mode"];
	        this.dirs = this.convertValues(source["dirs"], CryptDir);
	        this.outside = this.convertValues(source["outside"], CryptDir);
	        this.sites = this.convertValues(source["sites"], CryptSite);
	        this.docker = source["docker"];
	        this.docker_state = source["docker_state"];
	        this.live_restore = source["live_restore"];
	        this.auto_reboot = source["auto_reboot"];
	        this.plain = source["plain"];
	        this.missing = source["missing"];
	        this.files = source["files"];
	        this.mem_kb = source["mem_kb"];
	        this.free_kb = source["free_kb"];
	        this.image_kb = source["image_kb"];
	        this.used_kb = source["used_kb"];
	        this.vault_free_kb = source["vault_free_kb"];
	        this.expect_kb = source["expect_kb"];
	        this.swap = this.convertValues(source["swap"], CryptSwap);
	        this.swap_mode = source["swap_mode"];
	        this.backup = source["backup"];
	        this.backup_time = source["backup_time"];
	        this.backup_where = source["backup_where"];
	        this.backup_ok = source["backup_ok"];
	        this.job = this.convertValues(source["job"], CryptJob);
	        this.backup_job = this.convertValues(source["backup_job"], CryptJob);
	        this.remembered = source["remembered"];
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
	
	export class CryptPersonal {
	    kind: string;
	    title: string;
	    why: string;
	    paths: string[];
	
	    static createFrom(source: any = {}) {
	        return new CryptPersonal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.why = source["why"];
	        this.paths = source["paths"];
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
	export class JunkDetail {
	    name: string;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new JunkDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.bytes = source["bytes"];
	    }
	}
	export class DiskUse {
	    kind: string;
	    name: string;
	    bytes: number;
	    details: JunkDetail[];
	
	    static createFrom(source: any = {}) {
	        return new DiskUse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.bytes = source["bytes"];
	        this.details = this.convertValues(source["details"], JunkDetail);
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
	export class DockerLimits {
	    memory_mb: number;
	    swap_mb: number;
	    cpus: number;
	    pids: number;
	
	    static createFrom(source: any = {}) {
	        return new DockerLimits(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.memory_mb = source["memory_mb"];
	        this.swap_mb = source["swap_mb"];
	        this.cpus = source["cpus"];
	        this.pids = source["pids"];
	    }
	}
	export class DockerLimitsView {
	    limits: DockerLimits;
	    host_mem_mb: number;
	    host_cpus: number;
	    managed?: string;
	    coolify?: CoolifyLimits;
	
	    static createFrom(source: any = {}) {
	        return new DockerLimitsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.limits = this.convertValues(source["limits"], DockerLimits);
	        this.host_mem_mb = source["host_mem_mb"];
	        this.host_cpus = source["host_cpus"];
	        this.managed = source["managed"];
	        this.coolify = this.convertValues(source["coolify"], CoolifyLimits);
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
	export class DriftChange {
	    path: string;
	    title: string;
	    kind: string;
	    diff?: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new DriftChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.title = source["title"];
	        this.kind = source["kind"];
	        this.diff = source["diff"];
	        this.note = source["note"];
	    }
	}
	export class DriftView {
	    // Go type: time
	    baseline_at: any;
	    fresh: boolean;
	    watched: number;
	    changes: DriftChange[];
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new DriftView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.baseline_at = this.convertValues(source["baseline_at"], null);
	        this.fresh = source["fresh"];
	        this.watched = source["watched"];
	        this.changes = this.convertValues(source["changes"], DriftChange);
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
	export class ExposedPort {
	    proto: string;
	    port: number;
	    addr: string;
	    process: string;
	    pid?: number;
	    verdict: string;
	    reason: string;
	    docker: boolean;
	    ssh: boolean;
	    can_close: boolean;
	    risk?: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new ExposedPort(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.proto = source["proto"];
	        this.port = source["port"];
	        this.addr = source["addr"];
	        this.process = source["process"];
	        this.pid = source["pid"];
	        this.verdict = source["verdict"];
	        this.reason = source["reason"];
	        this.docker = source["docker"];
	        this.ssh = source["ssh"];
	        this.can_close = source["can_close"];
	        this.risk = source["risk"];
	        this.note = source["note"];
	    }
	}
	export class ExposureView {
	    firewall: string;
	    active: boolean;
	    policy: string;
	    note?: string;
	    ports: ExposedPort[];
	    open: number;
	    danger: number;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new ExposureView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.firewall = source["firewall"];
	        this.active = source["active"];
	        this.policy = source["policy"];
	        this.note = source["note"];
	        this.ports = this.convertValues(source["ports"], ExposedPort);
	        this.open = source["open"];
	        this.danger = source["danger"];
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
	export class FailedSource {
	    ip: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new FailedSource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ip = source["ip"];
	        this.count = source["count"];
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
	
	
	export class JunkItem {
	    key: string;
	    bytes: number;
	    count: number;
	    details: JunkDetail[];
	
	    static createFrom(source: any = {}) {
	        return new JunkItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.bytes = source["bytes"];
	        this.count = source["count"];
	        this.details = this.convertValues(source["details"], JunkDetail);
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
	export class KeyServer {
	    id: string;
	    name: string;
	    online: boolean;
	    key_file?: string;
	    auth: string;
	    // Go type: time
	    checked?: any;
	    unknown: AuthKey[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new KeyServer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.online = source["online"];
	        this.key_file = source["key_file"];
	        this.auth = source["auth"];
	        this.checked = this.convertValues(source["checked"], null);
	        this.unknown = this.convertValues(source["unknown"], AuthKey);
	        this.total = source["total"];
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
	export class KeyUse {
	    server_id: string;
	    server: string;
	    users: string[];
	    profile: boolean;
	    // Go type: time
	    checked: any;
	
	    static createFrom(source: any = {}) {
	        return new KeyUse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server_id = source["server_id"];
	        this.server = source["server"];
	        this.users = source["users"];
	        this.profile = source["profile"];
	        this.checked = this.convertValues(source["checked"], null);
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
	export class LocalKey {
	    name: string;
	    path?: string;
	    type: string;
	    fp: string;
	    pub: string;
	    comment: string;
	    // Go type: time
	    created?: any;
	    encrypted: boolean;
	    agent: boolean;
	    weak?: string;
	    uses: KeyUse[];
	
	    static createFrom(source: any = {}) {
	        return new LocalKey(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.type = source["type"];
	        this.fp = source["fp"];
	        this.pub = source["pub"];
	        this.comment = source["comment"];
	        this.created = this.convertValues(source["created"], null);
	        this.encrypted = source["encrypted"];
	        this.agent = source["agent"];
	        this.weak = source["weak"];
	        this.uses = this.convertValues(source["uses"], KeyUse);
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
	export class KeysView {
	    dir: string;
	    keys: LocalKey[];
	    servers: KeyServer[];
	
	    static createFrom(source: any = {}) {
	        return new KeysView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dir = source["dir"];
	        this.keys = this.convertValues(source["keys"], LocalKey);
	        this.servers = this.convertValues(source["servers"], KeyServer);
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
	
	export class LoginEvent {
	    // Go type: time
	    at: any;
	    user: string;
	    ip: string;
	    port: number;
	    method: string;
	    method_raw: string;
	    key_type?: string;
	    key_fp?: string;
	    key_name?: string;
	    origin: string;
	    local: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LoginEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = this.convertValues(source["at"], null);
	        this.user = source["user"];
	        this.ip = source["ip"];
	        this.port = source["port"];
	        this.method = source["method"];
	        this.method_raw = source["method_raw"];
	        this.key_type = source["key_type"];
	        this.key_fp = source["key_fp"];
	        this.key_name = source["key_name"];
	        this.origin = source["origin"];
	        this.local = source["local"];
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
	export class LoginInfo {
	    user: string;
	    is_root: boolean;
	    auth: string;
	    key_login: boolean;
	    key_file: string;
	    code_after_key: boolean;
	    password_login: boolean;
	    distro: string;
	    apt: boolean;
	    ssh_port: number;
	
	    static createFrom(source: any = {}) {
	        return new LoginInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.user = source["user"];
	        this.is_root = source["is_root"];
	        this.auth = source["auth"];
	        this.key_login = source["key_login"];
	        this.key_file = source["key_file"];
	        this.code_after_key = source["code_after_key"];
	        this.password_login = source["password_login"];
	        this.distro = source["distro"];
	        this.apt = source["apt"];
	        this.ssh_port = source["ssh_port"];
	    }
	}
	export class LoginsView {
	    events: LoginEvent[];
	    failed: FailedSource[];
	    failed_total: number;
	    source: string;
	    // Go type: time
	    tracked_from?: any;
	    others: number;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new LoginsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.events = this.convertValues(source["events"], LoginEvent);
	        this.failed = this.convertValues(source["failed"], FailedSource);
	        this.failed_total = source["failed_total"];
	        this.source = source["source"];
	        this.tracked_from = this.convertValues(source["tracked_from"], null);
	        this.others = source["others"];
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
	export class RebootInfo {
	    required: boolean;
	    packages: string[];
	    kernel?: string;
	    newest_kernel?: string;
	
	    static createFrom(source: any = {}) {
	        return new RebootInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.required = source["required"];
	        this.packages = source["packages"];
	        this.kernel = source["kernel"];
	        this.newest_kernel = source["newest_kernel"];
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
	export class RotateStep {
	    id: string;
	    title: string;
	    status: string;
	    text?: string;
	
	    static createFrom(source: any = {}) {
	        return new RotateStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.status = source["status"];
	        this.text = source["text"];
	    }
	}
	export class RotateResult {
	    steps: RotateStep[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new RotateResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steps = this.convertValues(source["steps"], RotateStep);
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
	    local_cc?: string;
	    exit_cc?: string;
	    seen_cc?: string;
	    server_ip?: string;
	    server_cc?: string;
	    local_hidden?: boolean;
	    seen_tor?: boolean;
	    circuit?: transport.TorRelay[];
	    circuit_note?: string;
	    geo_source?: string;
	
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
	        this.local_cc = source["local_cc"];
	        this.exit_cc = source["exit_cc"];
	        this.seen_cc = source["seen_cc"];
	        this.server_ip = source["server_ip"];
	        this.server_cc = source["server_cc"];
	        this.local_hidden = source["local_hidden"];
	        this.seen_tor = source["seen_tor"];
	        this.circuit = this.convertValues(source["circuit"], transport.TorRelay);
	        this.circuit_note = source["circuit_note"];
	        this.geo_source = source["geo_source"];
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
	export class SaveLogResult {
	    path: string;
	    bytes: number;
	    cut: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SaveLogResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.bytes = source["bytes"];
	        this.cut = source["cut"];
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
	export class ScheduledTask {
	    kind: string;
	    source: string;
	    user?: string;
	    schedule: string;
	    when: string;
	    command: string;
	    next?: string;
	    last?: string;
	    origin: string;
	    suspect?: string;
	
	    static createFrom(source: any = {}) {
	        return new ScheduledTask(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.source = source["source"];
	        this.user = source["user"];
	        this.schedule = source["schedule"];
	        this.when = source["when"];
	        this.command = source["command"];
	        this.next = source["next"];
	        this.last = source["last"];
	        this.origin = source["origin"];
	        this.suspect = source["suspect"];
	    }
	}
	export class ScheduledView {
	    tasks: ScheduledTask[];
	    suspects: number;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new ScheduledView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tasks = this.convertValues(source["tasks"], ScheduledTask);
	        this.suspects = source["suspects"];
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
	export class ScoreChange {
	    check_id: string;
	    title: string;
	    from: string;
	    to: string;
	    points: number;
	    evidence?: string;
	
	    static createFrom(source: any = {}) {
	        return new ScoreChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.check_id = source["check_id"];
	        this.title = source["title"];
	        this.from = source["from"];
	        this.to = source["to"];
	        this.points = source["points"];
	        this.evidence = source["evidence"];
	    }
	}
	export class ScorePoint {
	    // Go type: time
	    at: any;
	    total: number;
	    delta: number;
	    changes: ScoreChange[];
	
	    static createFrom(source: any = {}) {
	        return new ScorePoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = this.convertValues(source["at"], null);
	        this.total = source["total"];
	        this.delta = source["delta"];
	        this.changes = this.convertValues(source["changes"], ScoreChange);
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
	export class ServerCleanupRequest {
	    keys: string[];
	    packages: string[];
	
	    static createFrom(source: any = {}) {
	        return new ServerCleanupRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.keys = source["keys"];
	        this.packages = source["packages"];
	    }
	}
	export class ServerJunk {
	    busy: boolean;
	    size: number;
	    used: number;
	    items: JunkItem[];
	    docker: number;
	    volumes: JunkDetail[];
	    held: JunkDetail[];
	    uses: DiskUse[];
	    no_folders: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ServerJunk(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.busy = source["busy"];
	        this.size = source["size"];
	        this.used = source["used"];
	        this.items = this.convertValues(source["items"], JunkItem);
	        this.docker = source["docker"];
	        this.volumes = this.convertValues(source["volumes"], JunkDetail);
	        this.held = this.convertValues(source["held"], JunkDetail);
	        this.uses = this.convertValues(source["uses"], DiskUse);
	        this.no_folders = source["no_folders"];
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
	
	export class UpdateInfo {
	    version: string;
	    notes: string;
	    page: string;
	    size: number;
	    ready: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.notes = source["notes"];
	        this.page = source["page"];
	        this.size = source["size"];
	        this.ready = source["ready"];
	    }
	}
	export class UserView {
	    name: string;
	    uid: number;
	    home: string;
	    shell: string;
	    system: boolean;
	    shell_ok: boolean;
	    password: string;
	    sudo: boolean;
	    nopasswd: boolean;
	    keys: AuthKey[];
	    can_ssh: boolean;
	    ssh_how: string;
	    flags: string[];
	    bad: boolean;
	    last_login?: string;
	
	    static createFrom(source: any = {}) {
	        return new UserView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.uid = source["uid"];
	        this.home = source["home"];
	        this.shell = source["shell"];
	        this.system = source["system"];
	        this.shell_ok = source["shell_ok"];
	        this.password = source["password"];
	        this.sudo = source["sudo"];
	        this.nopasswd = source["nopasswd"];
	        this.keys = this.convertValues(source["keys"], AuthKey);
	        this.can_ssh = source["can_ssh"];
	        this.ssh_how = source["ssh_how"];
	        this.flags = source["flags"];
	        this.bad = source["bad"];
	        this.last_login = source["last_login"];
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
	export class UsersView {
	    users: UserView[];
	    hidden: number;
	    sshd: Record<string, string>;
	    problems: number;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new UsersView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.users = this.convertValues(source["users"], UserView);
	        this.hidden = source["hidden"];
	        this.sshd = source["sshd"];
	        this.problems = source["problems"];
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
	    Coolify: boolean;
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
	        this.Coolify = source["Coolify"];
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
	    missing?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Route(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.Hops = this.convertValues(source["Hops"], Hop);
	        this.missing = source["missing"];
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
	export class TorRelay {
	    role: string;
	    nick?: string;
	    fp?: string;
	    ip?: string;
	    country?: string;
	
	    static createFrom(source: any = {}) {
	        return new TorRelay(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.nick = source["nick"];
	        this.fp = source["fp"];
	        this.ip = source["ip"];
	        this.country = source["country"];
	    }
	}

}

