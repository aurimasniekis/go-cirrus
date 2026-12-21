import type { components } from './schema.gen'

type Schemas = components['schemas']

export type User = Schemas['IdentityUser']
export type UserInput = Schemas['HttpapiUserBody']
export type AuditEvent = Schemas['HttpapiAuditEvent']
export type HealthReport = Schemas['HealthReport']
export type HealthCheck = Schemas['HealthCheckResult']

// ---- Weather ---------------------------------------------------------------------

export type Location = Schemas['CatalogLocation']
export type LocationInput = Schemas['CatalogLocationInput']
export type Binding = Schemas['CatalogBinding']
export type BindInput = Schemas['CatalogBindInput']
export type Site = Schemas['CatalogSite']
export type Place = Schemas['HttpapiPlaceResult']
export type Privacy = Location['privacy']

export type Provider = Schemas['CatalogProvider']
export type ProviderInput = Schemas['CatalogProviderInput']
export type ProviderConfig = Schemas['ProviderConfig']
export type ProviderType = Schemas['HttpapiAdapterInfo']
export type CapabilitySpec = Schemas['ProviderCapabilitySpec']
export type ProviderHealth = Provider['health']

export type MetricInfo = Schemas['WeatherMetricInfo']
export type Current = Schemas['WxviewCurrent']
export type MetricValue = Schemas['WxviewMetricValue']
export type Source = Schemas['WxviewSource']
export type Freshness = Source['freshness']
export type Forecast = Schemas['WxviewForecast']
export type ForecastPoint = Schemas['WxviewPoint']
export type ForecastDay = Schemas['WxviewDay']
/** A metric the answering forecast source lacks, filled in from another provider. */
export type Supplement = Schemas['WxviewSupplement']
export type Comparison = Schemas['WxviewComparison']
export type Series = Schemas['WxviewSeries']
export type Spread = Schemas['WxviewSpread']
export type History = Schemas['WxviewHistory']
export type HistoryRow = Schemas['WxviewHistoryRow']
export type Statistics = Schemas['WxviewStatistics']
export type Stat = Schemas['WxviewStat']
export type Accuracy = Schemas['WxviewAccuracy']
export type ProviderAccuracy = Schemas['WxviewProviderAccuracy']
export type Score = Schemas['WxviewScore']
export type Air = Schemas['WxviewAir']
export type Nearby = Schemas['WxviewNearby']
export type NearbySensor = Schemas['WxviewNearbySensor']
export type AirPoint = Schemas['WxviewAirPoint']
export type SunTimes = Schemas['WeatherSunTimes']
export type Snapshot = Schemas['WxstoreSnapshot']
export type LocationRef = Schemas['WxviewLocationRef']

export type Job = Schemas['CollectorJob']
export type Backfill = Schemas['CollectorBackfill']

export type Alert = Schemas['AlertsAlert']
export type AlertSeverity = Alert['severity']
export type AlertStatus = Alert['status']
export type AlertHistoryEntry = Schemas['AlertsHistoryEntry']

export type Rule = Schemas['RulesRule']
export type RuleInput = Schemas['RulesInput']
export type RuleDefinition = Schemas['RulesDefinition']
export type RuleCondition = Schemas['RulesCondition']
export type RuleState = Schemas['RulesState']
export type RuleStateName = RuleState['state']
export type RuleHistoryEntry = Schemas['RulesHistoryEntry']
export type RuleTestResult = Schemas['RulesTestResult']
export type RuleEvaluation = Schemas['RulesEvaluation']

// ---- MCP and publishing ----------------------------------------------------------

export type McpClient = Schemas['ClientsClient']
export type McpClientInput = Schemas['ClientsInput']
export type McpToken = Schemas['ClientsToken']
export type McpRequest = Schemas['ClientsRequest']

export type PulseStatus = Schemas['PublishPulseStatus']
export type PublishedEvent = Schemas['Published']
export type EventType = Schemas['PublishTypeInfo']
export type Webhook = Schemas['PublishWebhook']
export type WebhookInput = Schemas['PublishWebhookInput']
export type Delivery = Schemas['PublishDelivery']

// ---- Settings --------------------------------------------------------------------

export type GeneralSettings = Schemas['SettingsGeneral']
export type UnitSettings = Schemas['SettingsUnits']
export type CollectionSettings = Schemas['SettingsCollection']
export type RetentionSettings = Schemas['SettingsRetention']
export type NetworkSettings = Schemas['SettingsNetwork']
export type PulseSettings = Schemas['SettingsPulse']
export type Preferences = Schemas['HttpapiPreferences']
export type UnitPrefs = Schemas['WeatherUnitPrefs']
