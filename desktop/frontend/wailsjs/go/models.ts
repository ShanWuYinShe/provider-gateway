export namespace config {
	
	export class QuotaWindowFormat {
	    label: string;
	    percent: string;
	    status?: string;
	    resetsAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new QuotaWindowFormat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.percent = source["percent"];
	        this.status = source["status"];
	        this.resetsAt = source["resetsAt"];
	    }
	}
	export class QuotaFormat {
	    label?: string;
	    unit?: string;
	    total?: string;
	    used?: string;
	    remaining?: string;
	    unlimited?: string;
	    resetsAt?: string;
	    values?: Record<string, string>;
	    windows?: QuotaWindowFormat[];
	    compact?: boolean;
	    optional?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new QuotaFormat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.unit = source["unit"];
	        this.total = source["total"];
	        this.used = source["used"];
	        this.remaining = source["remaining"];
	        this.unlimited = source["unlimited"];
	        this.resetsAt = source["resetsAt"];
	        this.values = source["values"];
	        this.windows = this.convertValues(source["windows"], QuotaWindowFormat);
	        this.compact = source["compact"];
	        this.optional = source["optional"];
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

export namespace desktopapp {
	
	export class AutoStartView {
	    supported: boolean;
	    enabled: boolean;
	    path?: string;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new AutoStartView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.supported = source["supported"];
	        this.enabled = source["enabled"];
	        this.path = source["path"];
	        this.detail = source["detail"];
	    }
	}
	export class CustomEndpointInput {
	    apiKey?: string;
	    baseUrl: string;
	    protocols: string[];
	    protocolUrls?: Record<string, string>;
	    modelsUrl?: string;
	    quotaUrl?: string;
	    quotaFormat?: config.QuotaFormat;
	    quotaAuth?: string;
	
	    static createFrom(source: any = {}) {
	        return new CustomEndpointInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.apiKey = source["apiKey"];
	        this.baseUrl = source["baseUrl"];
	        this.protocols = source["protocols"];
	        this.protocolUrls = source["protocolUrls"];
	        this.modelsUrl = source["modelsUrl"];
	        this.quotaUrl = source["quotaUrl"];
	        this.quotaFormat = this.convertValues(source["quotaFormat"], config.QuotaFormat);
	        this.quotaAuth = source["quotaAuth"];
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
	export class DailyCheckinView {
	    enabled: boolean;
	    runnable: boolean;
	    canRun: boolean;
	    at: string;
	    status?: string;
	    credit?: number;
	    dailyCredit?: number;
	    streakDays?: number;
	    message?: string;
	    error?: string;
	    checkedAt?: string;
	    nextRetryAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new DailyCheckinView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.runnable = source["runnable"];
	        this.canRun = source["canRun"];
	        this.at = source["at"];
	        this.status = source["status"];
	        this.credit = source["credit"];
	        this.dailyCredit = source["dailyCredit"];
	        this.streakDays = source["streakDays"];
	        this.message = source["message"];
	        this.error = source["error"];
	        this.checkedAt = source["checkedAt"];
	        this.nextRetryAt = source["nextRetryAt"];
	    }
	}
	export class DiagnosticItem {
	    id: string;
	    title: string;
	    status: string;
	    detail?: string;
	    action?: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.status = source["status"];
	        this.detail = source["detail"];
	        this.action = source["action"];
	    }
	}
	export class DiagnosticsReport {
	    items: DiagnosticItem[];
	    checkedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticsReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], DiagnosticItem);
	        this.checkedAt = source["checkedAt"];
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
	export class EndpointView {
	    baseUrl: string;
	    protocols: string[];
	    protocolUrls?: Record<string, string>;
	    modelsUrl?: string;
	    quotaUrl?: string;
	    quotaFormat?: config.QuotaFormat;
	    quotaAuth?: string;
	    apiKeySet: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EndpointView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.baseUrl = source["baseUrl"];
	        this.protocols = source["protocols"];
	        this.protocolUrls = source["protocolUrls"];
	        this.modelsUrl = source["modelsUrl"];
	        this.quotaUrl = source["quotaUrl"];
	        this.quotaFormat = this.convertValues(source["quotaFormat"], config.QuotaFormat);
	        this.quotaAuth = source["quotaAuth"];
	        this.apiKeySet = source["apiKeySet"];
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
	export class HarnessBackupFileView {
	    path: string;
	    existed: boolean;
	    size?: number;
	
	    static createFrom(source: any = {}) {
	        return new HarnessBackupFileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.existed = source["existed"];
	        this.size = source["size"];
	    }
	}
	export class HarnessBackupView {
	    id: string;
	    label: string;
	    createdAt: string;
	    files: HarnessBackupFileView[];
	
	    static createFrom(source: any = {}) {
	        return new HarnessBackupView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.createdAt = source["createdAt"];
	        this.files = this.convertValues(source["files"], HarnessBackupFileView);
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
	export class HarnessExportFileView {
	    id: string;
	    name: string;
	    path: string;
	    pathSource?: string;
	    exists: boolean;
	    content?: string;
	    bytes: number;
	    truncated?: boolean;
	    masked?: boolean;
	    stale?: boolean;
	    expectedBytes?: number;
	    modifiedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new HarnessExportFileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.pathSource = source["pathSource"];
	        this.exists = source["exists"];
	        this.content = source["content"];
	        this.bytes = source["bytes"];
	        this.truncated = source["truncated"];
	        this.masked = source["masked"];
	        this.stale = source["stale"];
	        this.expectedBytes = source["expectedBytes"];
	        this.modifiedAt = source["modifiedAt"];
	    }
	}
	export class HarnessExportResult {
	    id: string;
	    name: string;
	    path: string;
	    modelCount: number;
	    bytes: number;
	    applied?: boolean;
	    backupId?: string;
	    files?: string[];
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new HarnessExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.modelCount = source["modelCount"];
	        this.bytes = source["bytes"];
	        this.applied = source["applied"];
	        this.backupId = source["backupId"];
	        this.files = source["files"];
	        this.message = source["message"];
	    }
	}
	export class HarnessTargetView {
	    path: string;
	    label: string;
	    kind: string;
	    profile?: string;
	    displayName?: string;
	    exists: boolean;
	    selected: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HarnessTargetView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.label = source["label"];
	        this.kind = source["kind"];
	        this.profile = source["profile"];
	        this.displayName = source["displayName"];
	        this.exists = source["exists"];
	        this.selected = source["selected"];
	    }
	}
	export class HarnessModelRow {
	    slug: string;
	    displayName: string;
	    contextWindow: number;
	    maxContextWindow?: number;
	    reasoningLevels?: string[];
	    nonReasoning?: boolean;
	    inheritsCatalog?: boolean;
	    reasoningEmpty?: boolean;
	    maxTokens?: number;
	    input?: string[];
	
	    static createFrom(source: any = {}) {
	        return new HarnessModelRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.slug = source["slug"];
	        this.displayName = source["displayName"];
	        this.contextWindow = source["contextWindow"];
	        this.maxContextWindow = source["maxContextWindow"];
	        this.reasoningLevels = source["reasoningLevels"];
	        this.nonReasoning = source["nonReasoning"];
	        this.inheritsCatalog = source["inheritsCatalog"];
	        this.reasoningEmpty = source["reasoningEmpty"];
	        this.maxTokens = source["maxTokens"];
	        this.input = source["input"];
	    }
	}
	export class HarnessExportView {
	    id: string;
	    name: string;
	    description: string;
	    format: string;
	    fileName: string;
	    defaultPath: string;
	    hint: string;
	    modelCount: number;
	    models?: HarnessModelRow[];
	    backupDir?: string;
	    configPath?: string;
	    autoSyncEnabled: boolean;
	    applied: boolean;
	    backups?: HarnessBackupView[];
	    sig: string;
	    appliedSig?: string;
	    verifyLabel?: string;
	    verifyHint?: string;
	    appliedStale?: boolean;
	    targets?: HarnessTargetView[];
	
	    static createFrom(source: any = {}) {
	        return new HarnessExportView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.format = source["format"];
	        this.fileName = source["fileName"];
	        this.defaultPath = source["defaultPath"];
	        this.hint = source["hint"];
	        this.modelCount = source["modelCount"];
	        this.models = this.convertValues(source["models"], HarnessModelRow);
	        this.backupDir = source["backupDir"];
	        this.configPath = source["configPath"];
	        this.autoSyncEnabled = source["autoSyncEnabled"];
	        this.applied = source["applied"];
	        this.backups = this.convertValues(source["backups"], HarnessBackupView);
	        this.sig = source["sig"];
	        this.appliedSig = source["appliedSig"];
	        this.verifyLabel = source["verifyLabel"];
	        this.verifyHint = source["verifyHint"];
	        this.appliedStale = source["appliedStale"];
	        this.targets = this.convertValues(source["targets"], HarnessTargetView);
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
	
	export class HarnessPreviewFile {
	    path: string;
	    role: string;
	    existed: boolean;
	    changed: boolean;
	    bytes: number;
	    blockRemoved?: string;
	    blockAdded?: string;
	    added?: string[];
	    removed?: string[];
	    truncated?: boolean;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new HarnessPreviewFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.role = source["role"];
	        this.existed = source["existed"];
	        this.changed = source["changed"];
	        this.bytes = source["bytes"];
	        this.blockRemoved = source["blockRemoved"];
	        this.blockAdded = source["blockAdded"];
	        this.added = source["added"];
	        this.removed = source["removed"];
	        this.truncated = source["truncated"];
	        this.note = source["note"];
	    }
	}
	export class HarnessPreview {
	    id: string;
	    name: string;
	    sig: string;
	    files: HarnessPreviewFile[];
	
	    static createFrom(source: any = {}) {
	        return new HarnessPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.sig = source["sig"];
	        this.files = this.convertValues(source["files"], HarnessPreviewFile);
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
	
	export class HarnessProfileVerify {
	    profile: string;
	    label: string;
	    status: string;
	    summary: string;
	    checked?: number;
	    issues?: string[];
	    wiring?: string[];
	
	    static createFrom(source: any = {}) {
	        return new HarnessProfileVerify(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profile = source["profile"];
	        this.label = source["label"];
	        this.status = source["status"];
	        this.summary = source["summary"];
	        this.checked = source["checked"];
	        this.issues = source["issues"];
	        this.wiring = source["wiring"];
	    }
	}
	
	export class HarnessVerifyResult {
	    id: string;
	    name: string;
	    status: string;
	    summary: string;
	    checked: number;
	    issues?: string[];
	    wiring?: string[];
	    profiles?: HarnessProfileVerify[];
	
	    static createFrom(source: any = {}) {
	        return new HarnessVerifyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.summary = source["summary"];
	        this.checked = source["checked"];
	        this.issues = source["issues"];
	        this.wiring = source["wiring"];
	        this.profiles = this.convertValues(source["profiles"], HarnessProfileVerify);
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
	export class ModelView {
	    id: string;
	    publicId: string;
	    displayName?: string;
	    displayAlias?: string;
	    price?: string;
	    contextWindow: number;
	    contextWindows?: number[];
	    selectedContextWindow?: number;
	    maxTokens: number;
	    input: string[];
	    reasoning: boolean;
	    enabled: boolean;
	    formats: string[];
	
	    static createFrom(source: any = {}) {
	        return new ModelView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.publicId = source["publicId"];
	        this.displayName = source["displayName"];
	        this.displayAlias = source["displayAlias"];
	        this.price = source["price"];
	        this.contextWindow = source["contextWindow"];
	        this.contextWindows = source["contextWindows"];
	        this.selectedContextWindow = source["selectedContextWindow"];
	        this.maxTokens = source["maxTokens"];
	        this.input = source["input"];
	        this.reasoning = source["reasoning"];
	        this.enabled = source["enabled"];
	        this.formats = source["formats"];
	    }
	}
	export class PresetView {
	    name: string;
	    type: string;
	    label: string;
	    description: string;
	    apiKeyEnv?: string;
	    baseUrl?: string;
	    quotaKind?: string;
	    region?: string;
	    added: boolean;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PresetView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.apiKeyEnv = source["apiKeyEnv"];
	        this.baseUrl = source["baseUrl"];
	        this.quotaKind = source["quotaKind"];
	        this.region = source["region"];
	        this.added = source["added"];
	        this.enabled = source["enabled"];
	    }
	}
	export class QuotaView {
	    status: string;
	    kind?: string;
	    summary?: string;
	    error?: string;
	    checkedAt?: string;
	    metrics?: providers.QuotaMetric[];
	    values?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new QuotaView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.kind = source["kind"];
	        this.summary = source["summary"];
	        this.error = source["error"];
	        this.checkedAt = source["checkedAt"];
	        this.metrics = this.convertValues(source["metrics"], providers.QuotaMetric);
	        this.values = source["values"];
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
	export class ProviderView {
	    name: string;
	    type: string;
	    label?: string;
	    description?: string;
	    isBuiltin: boolean;
	    enabled: boolean;
	    keyEnvs: string[];
	    apiKeySet: boolean;
	    apiKeyFromEnv?: string;
	    isWorkBuddy: boolean;
	    catalogErr: string;
	    models: ModelView[];
	    endpoint?: EndpointView;
	    quota?: QuotaView;
	    dailyCheckin?: DailyCheckinView;
	
	    static createFrom(source: any = {}) {
	        return new ProviderView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.isBuiltin = source["isBuiltin"];
	        this.enabled = source["enabled"];
	        this.keyEnvs = source["keyEnvs"];
	        this.apiKeySet = source["apiKeySet"];
	        this.apiKeyFromEnv = source["apiKeyFromEnv"];
	        this.isWorkBuddy = source["isWorkBuddy"];
	        this.catalogErr = source["catalogErr"];
	        this.models = this.convertValues(source["models"], ModelView);
	        this.endpoint = this.convertValues(source["endpoint"], EndpointView);
	        this.quota = this.convertValues(source["quota"], QuotaView);
	        this.dailyCheckin = this.convertValues(source["dailyCheckin"], DailyCheckinView);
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
	
	export class State {
	    listen: string;
	    displayBase: string;
	    apiBase: string;
	    proxy: string;
	    gatewayKeySet: boolean;
	    running: boolean;
	    serveErr: string;
	    configPath: string;
	    enabledCount: number;
	    totalCount: number;
	    codexCatalogCount: number;
	    codexCatalogErr?: string;
	    exportRewriteErr?: string;
	    exportSyncErr?: string;
	    autoStart: AutoStartView;
	    startGatewayOnLaunch: boolean;
	    harnesses: HarnessExportView[];
	    providers: ProviderView[];
	    presets: PresetView[];
	    quotaUpdatedAt?: string;
	    quotaRefreshIntervalSeconds: number;
	    monitoring: monitor.Snapshot;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.listen = source["listen"];
	        this.displayBase = source["displayBase"];
	        this.apiBase = source["apiBase"];
	        this.proxy = source["proxy"];
	        this.gatewayKeySet = source["gatewayKeySet"];
	        this.running = source["running"];
	        this.serveErr = source["serveErr"];
	        this.configPath = source["configPath"];
	        this.enabledCount = source["enabledCount"];
	        this.totalCount = source["totalCount"];
	        this.codexCatalogCount = source["codexCatalogCount"];
	        this.codexCatalogErr = source["codexCatalogErr"];
	        this.exportRewriteErr = source["exportRewriteErr"];
	        this.exportSyncErr = source["exportSyncErr"];
	        this.autoStart = this.convertValues(source["autoStart"], AutoStartView);
	        this.startGatewayOnLaunch = source["startGatewayOnLaunch"];
	        this.harnesses = this.convertValues(source["harnesses"], HarnessExportView);
	        this.providers = this.convertValues(source["providers"], ProviderView);
	        this.presets = this.convertValues(source["presets"], PresetView);
	        this.quotaUpdatedAt = source["quotaUpdatedAt"];
	        this.quotaRefreshIntervalSeconds = source["quotaRefreshIntervalSeconds"];
	        this.monitoring = this.convertValues(source["monitoring"], monitor.Snapshot);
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

export namespace monitor {
	
	export class ClientMetric {
	    client: string;
	    requests: number;
	    successful: number;
	    errors: number;
	    successRate: number;
	    inputTokens: number;
	    outputTokens: number;
	    cachedTokens: number;
	    cacheHitRate?: number;
	    lastSeenAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new ClientMetric(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.client = source["client"];
	        this.requests = source["requests"];
	        this.successful = source["successful"];
	        this.errors = source["errors"];
	        this.successRate = source["successRate"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.cachedTokens = source["cachedTokens"];
	        this.cacheHitRate = source["cacheHitRate"];
	        this.lastSeenAt = source["lastSeenAt"];
	    }
	}
	export class ProviderMetric {
	    provider: string;
	    requests: number;
	    successful: number;
	    errors: number;
	    successRate: number;
	    inputTokens: number;
	    outputTokens: number;
	    cachedTokens: number;
	    cacheHitRate?: number;
	    avgDurationMs: number;
	    lastStatus: number;
	    lastRequestAt?: string;
	    lastError?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderMetric(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.requests = source["requests"];
	        this.successful = source["successful"];
	        this.errors = source["errors"];
	        this.successRate = source["successRate"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.cachedTokens = source["cachedTokens"];
	        this.cacheHitRate = source["cacheHitRate"];
	        this.avgDurationMs = source["avgDurationMs"];
	        this.lastStatus = source["lastStatus"];
	        this.lastRequestAt = source["lastRequestAt"];
	        this.lastError = source["lastError"];
	    }
	}
	export class RequestRecord {
	    id: number;
	    startedAt: string;
	    provider?: string;
	    model?: string;
	    client: string;
	    protocol: string;
	    stream: boolean;
	    status: number;
	    durationMs: number;
	    inputTokens: number;
	    outputTokens: number;
	    cachedTokens: number;
	    cacheHitRate?: number;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new RequestRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.startedAt = source["startedAt"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.client = source["client"];
	        this.protocol = source["protocol"];
	        this.stream = source["stream"];
	        this.status = source["status"];
	        this.durationMs = source["durationMs"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.cachedTokens = source["cachedTokens"];
	        this.cacheHitRate = source["cacheHitRate"];
	        this.error = source["error"];
	    }
	}
	export class Snapshot {
	    recentLimit: number;
	    totalRequests: number;
	    startedAt: string;
	    providers: ProviderMetric[];
	    clients: ClientMetric[];
	    recent: RequestRecord[];
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.recentLimit = source["recentLimit"];
	        this.totalRequests = source["totalRequests"];
	        this.startedAt = source["startedAt"];
	        this.providers = this.convertValues(source["providers"], ProviderMetric);
	        this.clients = this.convertValues(source["clients"], ClientMetric);
	        this.recent = this.convertValues(source["recent"], RequestRecord);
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

export namespace providers {
	
	export class QuotaMetric {
	    label?: string;
	    kind: string;
	    text: string;
	    percent?: number;
	    resetsAt?: string;
	    status?: string;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new QuotaMetric(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.percent = source["percent"];
	        this.resetsAt = source["resetsAt"];
	        this.status = source["status"];
	        this.detail = source["detail"];
	    }
	}

}

