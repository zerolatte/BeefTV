const providerCredentialFields = ["baseUrl", "apiKey", "secretKey", "headers", "credentialRef", "referenceAssetOrigin", "referenceMediaTransport"] as const;

/** 持久化生成参数与仅请求期间可用的渠道凭据分开，服务端托管任务只接收参数。 */
export function splitGenerationProviderConfig(config: Record<string, unknown>) {
    const provider = { ...config };
    const credentials: Record<string, unknown> = {};
    for (const key of providerCredentialFields) {
        if (key in provider) credentials[key] = provider[key];
        delete provider[key];
    }
    return { provider, credentials };
}
