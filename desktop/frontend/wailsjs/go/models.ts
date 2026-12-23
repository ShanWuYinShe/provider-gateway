export namespace config {
	
	export class QuotaFormat {
	    label?: string;
	    unit?: string;
	    total?: string;
	    used?: string;
	    remaining?: string;
	    unlimited?: string;
	    resetsAt?: string;
	    values?: Record<string, string>;
	    compact?: boolean;
	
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
	        this.compact = source["compact"];
	    }
	}

}

export namespace desktopapp {
	
	export class CustomEndpointInput {
	    apiKey?: string;
	    baseUrl: string;
	    protocols: string[];
	    protocolUrls?: Record<string, string>;
	    modelsUrl?: string;
	    quotaUrl?: string;
	    quotaFormat?: config.QuotaFormat;
	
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
	export class HarnessExportResult {
	    id: string;
	    name: string;
	    path: string;
	    modelCount: number;
	    bytes: number;
	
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
	    configPath?: string;
	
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
	        this.configPath = source["configPath"];
	    }
	}
	export class ModelView {
	    id: string;
	    publicId: string;
	    contextWindow: number;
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
	        this.contextWindow = source["contextWindow"];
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
	    gatewayKeySet: boolean;
	    running: boolean;
	    serveErr: string;
	    configPath: string;
	    enabledCount: number;
	    totalCount: number;
	    codexCatalogCount: number;
	    codexCatalogErr?: string;
	    harnesses: HarnessExportView[];
	    providers: ProviderView[];
	    presets: PresetView[];
	    quotaUpdatedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.listen = source["listen"];
	        this.displayBase = source["displayBase"];
	        this.apiBase = source["apiBase"];
	        this.gatewayKeySet = source["gatewayKeySet"];
	        this.running = source["running"];
	        this.serveErr = source["serveErr"];
	        this.configPath = source["configPath"];
	        this.enabledCount = source["enabledCount"];
	        this.totalCount = source["totalCount"];
	        this.codexCatalogCount = source["codexCatalogCount"];
	        this.codexCatalogErr = source["codexCatalogErr"];
	        this.harnesses = this.convertValues(source["harnesses"], HarnessExportView);
	        this.providers = this.convertValues(source["providers"], ProviderView);
	        this.presets = this.convertValues(source["presets"], PresetView);
	        this.quotaUpdatedAt = source["quotaUpdatedAt"];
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

