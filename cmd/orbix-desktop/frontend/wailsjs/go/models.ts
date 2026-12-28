export namespace contracts {
	
	export class AddDomainRequest {
	    app: string;
	    hostname: string;
	    expose_mode?: string;
	    local_only?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AddDomainRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app = source["app"];
	        this.hostname = source["hostname"];
	        this.expose_mode = source["expose_mode"];
	        this.local_only = source["local_only"];
	    }
	}
	export class HealthCheckDTO {
	    path: string;
	    interval_sec: number;
	    timeout_sec: number;
	    retries: number;
	
	    static createFrom(source: any = {}) {
	        return new HealthCheckDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.interval_sec = source["interval_sec"];
	        this.timeout_sec = source["timeout_sec"];
	        this.retries = source["retries"];
	    }
	}
	export class ApplicationDTO {
	    id: string;
	    name: string;
	    description: string;
	    repo_url: string;
	    branch: string;
	    runtime_type: string;
	    runtime_version: string;
	    working_dir: string;
	    install_cmd: string;
	    build_cmd: string;
	    start_cmd: string;
	    deploy_strategy: string;
	    desired_port: number;
	    health_check: HealthCheckDTO;
	    restart_policy: string;
	    desired_state: string;
	    active_deployment_id?: string;
	    auto_deploy: boolean;
	    keep_releases: number;
	    agent_log_access: boolean;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ApplicationDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.repo_url = source["repo_url"];
	        this.branch = source["branch"];
	        this.runtime_type = source["runtime_type"];
	        this.runtime_version = source["runtime_version"];
	        this.working_dir = source["working_dir"];
	        this.install_cmd = source["install_cmd"];
	        this.build_cmd = source["build_cmd"];
	        this.start_cmd = source["start_cmd"];
	        this.deploy_strategy = source["deploy_strategy"];
	        this.desired_port = source["desired_port"];
	        this.health_check = this.convertValues(source["health_check"], HealthCheckDTO);
	        this.restart_policy = source["restart_policy"];
	        this.desired_state = source["desired_state"];
	        this.active_deployment_id = source["active_deployment_id"];
	        this.auto_deploy = source["auto_deploy"];
	        this.keep_releases = source["keep_releases"];
	        this.agent_log_access = source["agent_log_access"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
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
	export class ApplicationListResponse {
	    items: ApplicationDTO[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new ApplicationListResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], ApplicationDTO);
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
	export class ConfigureWebhookRequest {
	    secret?: string;
	    auto_deploy: boolean;
	    webhook_hostname?: string;
	    watch_paths?: string[];

	    static createFrom(source: any = {}) {
	        return new ConfigureWebhookRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.secret = source["secret"];
	        this.auto_deploy = source["auto_deploy"];
	        this.webhook_hostname = source["webhook_hostname"];
	        this.watch_paths = source["watch_paths"];
	    }
	}
	export class ConfigureWebhookResponse {
	    app_id: string;
	    app_name: string;
	    configured: boolean;
	    auto_deploy: boolean;
	    endpoint_path: string;
	    azure_endpoint_path: string;
	    webhook_secret: string;
	    webhook_hostname?: string;
	    watch_paths: string[];

	    static createFrom(source: any = {}) {
	        return new ConfigureWebhookResponse(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_id = source["app_id"];
	        this.app_name = source["app_name"];
	        this.configured = source["configured"];
	        this.auto_deploy = source["auto_deploy"];
	        this.endpoint_path = source["endpoint_path"];
	        this.azure_endpoint_path = source["azure_endpoint_path"];
	        this.webhook_secret = source["webhook_secret"];
	        this.webhook_hostname = source["webhook_hostname"];
	        this.watch_paths = source["watch_paths"];
	    }
	}
	export class CreateApplicationRequest {
	    name: string;
	    description?: string;
	    repo_url: string;
	    branch?: string;
	    runtime_type?: string;
	    runtime_version?: string;
	    working_dir?: string;
	    install_cmd?: string;
	    build_cmd?: string;
	    start_cmd?: string;
	    deploy_strategy?: string;
	    desired_port?: number;
	    health_check?: HealthCheckDTO;
	    restart_policy?: string;
	    auto_deploy?: boolean;
	    keep_releases?: number;
	
	    static createFrom(source: any = {}) {
	        return new CreateApplicationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.repo_url = source["repo_url"];
	        this.branch = source["branch"];
	        this.runtime_type = source["runtime_type"];
	        this.runtime_version = source["runtime_version"];
	        this.working_dir = source["working_dir"];
	        this.install_cmd = source["install_cmd"];
	        this.build_cmd = source["build_cmd"];
	        this.start_cmd = source["start_cmd"];
	        this.deploy_strategy = source["deploy_strategy"];
	        this.desired_port = source["desired_port"];
	        this.health_check = this.convertValues(source["health_check"], HealthCheckDTO);
	        this.restart_policy = source["restart_policy"];
	        this.auto_deploy = source["auto_deploy"];
	        this.keep_releases = source["keep_releases"];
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
	export class DeploymentDTO {
	    id: string;
	    app_id: string;
	    sequence_num: number;
	    commit_sha: string;
	    commit_message: string;
	    trigger_type: string;
	    status: string;
	    release_dir: string;
	    assigned_port: number;
	    error_message?: string;
	    log_path?: string;
	    // Go type: time
	    started_at?: any;
	    // Go type: time
	    finished_at?: any;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new DeploymentDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.app_id = source["app_id"];
	        this.sequence_num = source["sequence_num"];
	        this.commit_sha = source["commit_sha"];
	        this.commit_message = source["commit_message"];
	        this.trigger_type = source["trigger_type"];
	        this.status = source["status"];
	        this.release_dir = source["release_dir"];
	        this.assigned_port = source["assigned_port"];
	        this.error_message = source["error_message"];
	        this.log_path = source["log_path"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.finished_at = this.convertValues(source["finished_at"], null);
	        this.created_at = this.convertValues(source["created_at"], null);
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
	export class DeploymentListResponse {
	    items: DeploymentDTO[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new DeploymentListResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], DeploymentDTO);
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
	export class DomainDTO {
	    id: string;
	    app_id: string;
	    hostname: string;
	    expose_mode: string;
	    dns_provider?: string;
	    public_ip?: string;
	    cloudflare_zone_id?: string;
	    cloudflare_record_id?: string;
	    tunnel_route_status: string;
	    tls_verified: boolean;
	    last_error?: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new DomainDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.app_id = source["app_id"];
	        this.hostname = source["hostname"];
	        this.expose_mode = source["expose_mode"];
	        this.dns_provider = source["dns_provider"];
	        this.public_ip = source["public_ip"];
	        this.cloudflare_zone_id = source["cloudflare_zone_id"];
	        this.cloudflare_record_id = source["cloudflare_record_id"];
	        this.tunnel_route_status = source["tunnel_route_status"];
	        this.tls_verified = source["tls_verified"];
	        this.last_error = source["last_error"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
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
	export class DomainListResponse {
	    items: DomainDTO[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new DomainListResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], DomainDTO);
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
	export class EnvVarDTO {
	    key: string;
	    value?: string;
	    is_secret: boolean;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new EnvVarDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = source["value"];
	        this.is_secret = source["is_secret"];
	        this.updated_at = this.convertValues(source["updated_at"], null);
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
	export class EnvVarListResponse {
	    items: EnvVarDTO[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new EnvVarListResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], EnvVarDTO);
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
	export class GPUInfoDTO {
	    index: number;
	    name: string;
	    utilization_pct: number;
	    memory_used_mb: number;
	    memory_total_mb: number;
	    temperature_c: number;
	
	    static createFrom(source: any = {}) {
	        return new GPUInfoDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.name = source["name"];
	        this.utilization_pct = source["utilization_pct"];
	        this.memory_used_mb = source["memory_used_mb"];
	        this.memory_total_mb = source["memory_total_mb"];
	        this.temperature_c = source["temperature_c"];
	    }
	}
	export class GitTokenStatusResponse {
	    configured: boolean;
	
	    static createFrom(source: any = {}) {
	        return new GitTokenStatusResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	    }
	}
	export class GoDaddySetupRequest {
	    api_key?: string;
	    api_secret?: string;
	    public_ip?: string;
	
	    static createFrom(source: any = {}) {
	        return new GoDaddySetupRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.api_key = source["api_key"];
	        this.api_secret = source["api_secret"];
	        this.public_ip = source["public_ip"];
	    }
	}
	export class GoDaddyStatusDTO {
	    api_configured: boolean;
	    public_ip?: string;
	    detected_ip?: string;
	
	    static createFrom(source: any = {}) {
	        return new GoDaddyStatusDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.api_configured = source["api_configured"];
	        this.public_ip = source["public_ip"];
	        this.detected_ip = source["detected_ip"];
	    }
	}
	
	export class HealthResponse {
	    status: string;
	    version: string;
	    db_ok: boolean;
	    uptime_sec: number;
	    // Go type: time
	    timestamp: any;
	
	    static createFrom(source: any = {}) {
	        return new HealthResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.version = source["version"];
	        this.db_ok = source["db_ok"];
	        this.uptime_sec = source["uptime_sec"];
	        this.timestamp = this.convertValues(source["timestamp"], null);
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
	export class LogEntryDTO {
	    // Go type: time
	    timestamp: any;
	    stream: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new LogEntryDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.timestamp = this.convertValues(source["timestamp"], null);
	        this.stream = source["stream"];
	        this.message = source["message"];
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
	export class LogTailResponse {
	    app_id: string;
	    items: LogEntryDTO[];
	
	    static createFrom(source: any = {}) {
	        return new LogTailResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_id = source["app_id"];
	        this.items = this.convertValues(source["items"], LogEntryDTO);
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
	export class NginxSetupRequest {
	    enabled: boolean;
	    tls_mode: string;
	    certbot_email?: string;
	    wildcard_cert_path?: string;
	    wildcard_key_path?: string;
	
	    static createFrom(source: any = {}) {
	        return new NginxSetupRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.tls_mode = source["tls_mode"];
	        this.certbot_email = source["certbot_email"];
	        this.wildcard_cert_path = source["wildcard_cert_path"];
	        this.wildcard_key_path = source["wildcard_key_path"];
	    }
	}
	export class NginxStatusDTO {
	    supported: boolean;
	    enabled: boolean;
	    bridge_installed: boolean;
	    reload_mode?: string;
	    sites_dir?: string;
	    tls_mode: string;
	    certbot_email?: string;
	    certbot_found: boolean;
	    nginx_version?: string;
	    managed_sites: string[];
	    last_reload_at?: string;
	    last_error?: string;
	    bootstrap_hint?: string;
	
	    static createFrom(source: any = {}) {
	        return new NginxStatusDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.supported = source["supported"];
	        this.enabled = source["enabled"];
	        this.bridge_installed = source["bridge_installed"];
	        this.reload_mode = source["reload_mode"];
	        this.sites_dir = source["sites_dir"];
	        this.tls_mode = source["tls_mode"];
	        this.certbot_email = source["certbot_email"];
	        this.certbot_found = source["certbot_found"];
	        this.nginx_version = source["nginx_version"];
	        this.managed_sites = source["managed_sites"];
	        this.last_reload_at = source["last_reload_at"];
	        this.last_error = source["last_error"];
	        this.bootstrap_hint = source["bootstrap_hint"];
	    }
	}
	export class ProcessInstanceDTO {
	    id: string;
	    app_id: string;
	    deployment_id: string;
	    pid: number;
	    port: number;
	    status: string;
	    restart_count: number;
	    // Go type: time
	    started_at: any;
	    // Go type: time
	    stopped_at?: any;
	
	    static createFrom(source: any = {}) {
	        return new ProcessInstanceDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.app_id = source["app_id"];
	        this.deployment_id = source["deployment_id"];
	        this.pid = source["pid"];
	        this.port = source["port"];
	        this.status = source["status"];
	        this.restart_count = source["restart_count"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.stopped_at = this.convertValues(source["stopped_at"], null);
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
	export class ProcessMetricsDTO {
	    app_id: string;
	    deployment_id?: string;
	    pid: number;
	    port: number;
	    status: string;
	    restart_count: number;
	    uptime_sec: number;
	    cpu_percent: number;
	    memory_bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ProcessMetricsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_id = source["app_id"];
	        this.deployment_id = source["deployment_id"];
	        this.pid = source["pid"];
	        this.port = source["port"];
	        this.status = source["status"];
	        this.restart_count = source["restart_count"];
	        this.uptime_sec = source["uptime_sec"];
	        this.cpu_percent = source["cpu_percent"];
	        this.memory_bytes = source["memory_bytes"];
	    }
	}
	export class ProxyStatusDTO {
	    caddy_running: boolean;
	    caddy_proxy_addr?: string;
	    caddy_route_count: number;
	    nginx: NginxStatusDTO;
	
	    static createFrom(source: any = {}) {
	        return new ProxyStatusDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.caddy_running = source["caddy_running"];
	        this.caddy_proxy_addr = source["caddy_proxy_addr"];
	        this.caddy_route_count = source["caddy_route_count"];
	        this.nginx = this.convertValues(source["nginx"], NginxStatusDTO);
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
	export class RuntimeInfoDTO {
	    type: string;
	    available: boolean;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new RuntimeInfoDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.available = source["available"];
	        this.detail = source["detail"];
	    }
	}
	export class RuntimeListResponse {
	    items: RuntimeInfoDTO[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new RuntimeListResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], RuntimeInfoDTO);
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
	export class SetEnvVarRequest {
	    key: string;
	    value: string;
	    is_secret: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SetEnvVarRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = source["value"];
	        this.is_secret = source["is_secret"];
	    }
	}
	export class SystemInfoResponse {
	    version: string;
	    commit: string;
	    build_date: string;
	    go_version: string;
	    os: string;
	    arch: string;
	    hostname: string;
	    data_dir: string;
	    admin_addr: string;
	    uptime_sec: number;
	    application_count: number;
	    cpu_cores: number;
	    memory_total_bytes: number;
	    memory_used_percent: number;
	    disk_total_bytes: number;
	    disk_used_percent: number;
	    gpus?: GPUInfoDTO[];
	
	    static createFrom(source: any = {}) {
	        return new SystemInfoResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.commit = source["commit"];
	        this.build_date = source["build_date"];
	        this.go_version = source["go_version"];
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.hostname = source["hostname"];
	        this.data_dir = source["data_dir"];
	        this.admin_addr = source["admin_addr"];
	        this.uptime_sec = source["uptime_sec"];
	        this.application_count = source["application_count"];
	        this.cpu_cores = source["cpu_cores"];
	        this.memory_total_bytes = source["memory_total_bytes"];
	        this.memory_used_percent = source["memory_used_percent"];
	        this.disk_total_bytes = source["disk_total_bytes"];
	        this.disk_used_percent = source["disk_used_percent"];
	        this.gpus = this.convertValues(source["gpus"], GPUInfoDTO);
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
	export class TunnelSetupRequest {
	    account_id: string;
	    api_token: string;
	    tunnel_name?: string;
	    tunnel_id?: string;
	
	    static createFrom(source: any = {}) {
	        return new TunnelSetupRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.account_id = source["account_id"];
	        this.api_token = source["api_token"];
	        this.tunnel_name = source["tunnel_name"];
	        this.tunnel_id = source["tunnel_id"];
	    }
	}
	export class TunnelStatusDTO {
	    configured: boolean;
	    account_id?: string;
	    tunnel_id?: string;
	    tunnel_name?: string;
	    remote_status?: string;
	    connections: number;
	    cloudflared_running: boolean;
	    cloudflared_pid?: number;
	    caddy_running: boolean;
	    caddy_proxy_addr?: string;
	    caddy_route_count: number;
	
	    static createFrom(source: any = {}) {
	        return new TunnelStatusDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	        this.account_id = source["account_id"];
	        this.tunnel_id = source["tunnel_id"];
	        this.tunnel_name = source["tunnel_name"];
	        this.remote_status = source["remote_status"];
	        this.connections = source["connections"];
	        this.cloudflared_running = source["cloudflared_running"];
	        this.cloudflared_pid = source["cloudflared_pid"];
	        this.caddy_running = source["caddy_running"];
	        this.caddy_proxy_addr = source["caddy_proxy_addr"];
	        this.caddy_route_count = source["caddy_route_count"];
	    }
	}
	export class UpdateApplicationRequest {
	    description?: string;
	    repo_url?: string;
	    branch?: string;
	    runtime_type?: string;
	    runtime_version?: string;
	    working_dir?: string;
	    install_cmd?: string;
	    build_cmd?: string;
	    start_cmd?: string;
	    deploy_strategy?: string;
	    desired_port?: number;
	    health_check?: HealthCheckDTO;
	    restart_policy?: string;
	    auto_deploy?: boolean;
	    keep_releases?: number;
	
	    static createFrom(source: any = {}) {
	        return new UpdateApplicationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.description = source["description"];
	        this.repo_url = source["repo_url"];
	        this.branch = source["branch"];
	        this.runtime_type = source["runtime_type"];
	        this.runtime_version = source["runtime_version"];
	        this.working_dir = source["working_dir"];
	        this.install_cmd = source["install_cmd"];
	        this.build_cmd = source["build_cmd"];
	        this.start_cmd = source["start_cmd"];
	        this.deploy_strategy = source["deploy_strategy"];
	        this.desired_port = source["desired_port"];
	        this.health_check = this.convertValues(source["health_check"], HealthCheckDTO);
	        this.restart_policy = source["restart_policy"];
	        this.auto_deploy = source["auto_deploy"];
	        this.keep_releases = source["keep_releases"];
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
	export class WebhookEventDTO {
	    id: string;
	    delivery_id: string;
	    event_type: string;
	    branch?: string;
	    commit_sha?: string;
	    signature_valid: boolean;
	    status: string;
	    reason?: string;
	    // Go type: time
	    received_at: any;
	
	    static createFrom(source: any = {}) {
	        return new WebhookEventDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.delivery_id = source["delivery_id"];
	        this.event_type = source["event_type"];
	        this.branch = source["branch"];
	        this.commit_sha = source["commit_sha"];
	        this.signature_valid = source["signature_valid"];
	        this.status = source["status"];
	        this.reason = source["reason"];
	        this.received_at = this.convertValues(source["received_at"], null);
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
	export class SetWebhookWatchPathsRequest {
	    watch_paths: string[];

	    static createFrom(source: any = {}) {
	        return new SetWebhookWatchPathsRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.watch_paths = source["watch_paths"];
	    }
	}
	export class WebhookWatchPathsResponse {
	    app_id: string;
	    app_name: string;
	    watch_paths: string[];

	    static createFrom(source: any = {}) {
	        return new WebhookWatchPathsResponse(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_id = source["app_id"];
	        this.app_name = source["app_name"];
	        this.watch_paths = source["watch_paths"];
	    }
	}
	export class WebhookStatusResponse {
	    app_id: string;
	    app_name: string;
	    configured: boolean;
	    auto_deploy: boolean;
	    endpoint_path: string;
	    azure_endpoint_path: string;
	    watch_paths: string[];
	    recent_events: WebhookEventDTO[];
	
	    static createFrom(source: any = {}) {
	        return new WebhookStatusResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_id = source["app_id"];
	        this.app_name = source["app_name"];
	        this.configured = source["configured"];
	        this.auto_deploy = source["auto_deploy"];
	        this.endpoint_path = source["endpoint_path"];
	        this.azure_endpoint_path = source["azure_endpoint_path"];
	        this.watch_paths = source["watch_paths"];
	        this.recent_events = this.convertValues(source["recent_events"], WebhookEventDTO);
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
	export class AgentTokenDTO {
	    id: string;
	    name: string;
	    scopes: string[];
	    all_apps: boolean;
	    apps: string[];
	    status: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    expires_at: any;
	    // Go type: time
	    last_used_at?: any;
	    // Go type: time
	    revoked_at?: any;

	    static createFrom(source: any = {}) {
	        return new AgentTokenDTO(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.scopes = source["scopes"];
	        this.all_apps = source["all_apps"];
	        this.apps = source["apps"];
	        this.status = source["status"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.expires_at = this.convertValues(source["expires_at"], null);
	        this.last_used_at = this.convertValues(source["last_used_at"], null);
	        this.revoked_at = this.convertValues(source["revoked_at"], null);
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
	export class AgentTokenListResponse {
	    items: AgentTokenDTO[];
	    total: number;

	    static createFrom(source: any = {}) {
	        return new AgentTokenListResponse(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], AgentTokenDTO);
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
	export class CreateAgentTokenRequest {
	    name: string;
	    apps: string[];
	    expires_in_days?: number;

	    static createFrom(source: any = {}) {
	        return new CreateAgentTokenRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.apps = source["apps"];
	        this.expires_in_days = source["expires_in_days"];
	    }
	}
	export class CreateAgentTokenResponse {
	    token: AgentTokenDTO;
	    plaintext: string;

	    static createFrom(source: any = {}) {
	        return new CreateAgentTokenResponse(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = this.convertValues(source["token"], AgentTokenDTO);
	        this.plaintext = source["plaintext"];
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
	export class AgentSessionDTO {
	    id: string;
	    token_id: string;
	    token_name: string;
	    client_name: string;
	    client_version: string;
	    remote_addr: string;
	    connected: boolean;
	    // Go type: time
	    connected_at: any;
	    // Go type: time
	    last_activity_at: any;
	    calls_by_tool: Record<string, number>;
	    apps_read: string[];
	    open_follows: number;

	    static createFrom(source: any = {}) {
	        return new AgentSessionDTO(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.token_id = source["token_id"];
	        this.token_name = source["token_name"];
	        this.client_name = source["client_name"];
	        this.client_version = source["client_version"];
	        this.remote_addr = source["remote_addr"];
	        this.connected = source["connected"];
	        this.connected_at = this.convertValues(source["connected_at"], null);
	        this.last_activity_at = this.convertValues(source["last_activity_at"], null);
	        this.calls_by_tool = source["calls_by_tool"];
	        this.apps_read = source["apps_read"];
	        this.open_follows = source["open_follows"];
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
	export class AgentActivityDTO {
	    token_id: string;
	    token_name: string;
	    calls: number;
	    entries: number;
	    apps: string[];
	    // Go type: time
	    last_activity_at: any;

	    static createFrom(source: any = {}) {
	        return new AgentActivityDTO(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token_id = source["token_id"];
	        this.token_name = source["token_name"];
	        this.calls = source["calls"];
	        this.entries = source["entries"];
	        this.apps = source["apps"];
	        this.last_activity_at = this.convertValues(source["last_activity_at"], null);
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
	export class AgentSessionListResponse {
	    mcp_enabled: boolean;
	    items: AgentSessionDTO[];
	    connected_count: number;
	    activity: AgentActivityDTO[];

	    static createFrom(source: any = {}) {
	        return new AgentSessionListResponse(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mcp_enabled = source["mcp_enabled"];
	        this.items = this.convertValues(source["items"], AgentSessionDTO);
	        this.connected_count = source["connected_count"];
	        this.activity = this.convertValues(source["activity"], AgentActivityDTO);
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

export namespace main {
	
	export class ConnectionInfo {
	    connected: boolean;
	    data_dir: string;
	    admin_addr: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connected = source["connected"];
	        this.data_dir = source["data_dir"];
	        this.admin_addr = source["admin_addr"];
	        this.error = source["error"];
	    }
	}

}

