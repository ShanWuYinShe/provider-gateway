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
	export class ProviderView {
	    name: string;
	    type: string;
	    enabled: boolean;
	    keyEnvs: string[];
	    isWorkBuddy: boolean;
	    catalogErr: string;
	    models: ModelView[];
	    endpoint?: EndpointView;

	    static createFrom(source: any = {}) {
	        return new ProviderView(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.enabled = source["enabled"];
	        this.keyEnvs = source["keyEnvs"];
	        this.isWorkBuddy = source["isWorkBuddy"];
	        this.catalogErr = source["catalogErr"];
	        this.models = this.convertValues(source["models"], ModelView);
	        this.endpoint = this.convertValues(source["endpoint"], EndpointView);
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
	    providers: ProviderView[];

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
	        this.providers = this.convertValues(source["providers"], ProviderView);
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

