# Prometheus MCP Server

Bu basit bir Prometheus MCP (Model Context Protocol) serveridir. MCP protokolü üzerinden Prometheus metriklerini yönetmenizi sağlar.

## Özellikler

- **Counter artırma**: Prometheus counter metriklerini artırın
- **Gauge ayarlama**: Gauge metriklerinin değerini ayarlayın
- **Metrikleri görüntüleme**: Tüm metrikleri text formatında alın
- **HTTP endpoint**: `/metrics` endpoint'i üzerinden Prometheus scraping desteği (port 2112)

## Kurulum

```bash
go build -o prometheus-mcp main.go
```

## Kullanım

Sunucuyu başlatın:
```bash
./prometheus-mcp
```

Sunucu iki bileşenden oluşur:
1. **MCP Server**: stdio üzerinden çalışır ve MCP protokolü ile iletişim kurar
2. **Prometheus HTTP Server**: `http://localhost:2112/metrics` adresinde metrikleri sunar

## Mevcut MCP Araçları (Tools)

### 1. increment_counter
Counter metriğini artırır.

**Parametreler:**
- `name` (zorunlu): Counter'ın adı
- `label_key` (opsiyonel): Label anahtarı
- `label_value` (opsiyonel): Label değeri

**Örnek:**
```json
{
  "name": "my_counter",
  "label_key": "environment",
  "label_value": "production"
}
```

### 2. set_gauge
Gauge metriğinin değerini ayarlar.

**Parametreler:**
- `name` (zorunlu): Gauge'ın adı
- `value` (zorunlu): Ayarlanacak değer

**Örnek:**
```json
{
  "name": "my_gauge",
  "value": 42.5
}
```

### 3. get_metrics
Tüm Prometheus metriklerini text formatında döndürür.

**Parametreler:** Yok

## Prometheus Metrikleri

Sunucu otomatik olarak şu metrikleri toplar:
- `mcp_requests_total`: MCP isteklerinin toplam sayısı (tool bazında)
- `mcp_request_duration_seconds`: MCP isteklerinin süresi (histogram)
- `mcp_active_connections`: Aktif MCP bağlantı sayısı

## Mimari

```
┌──────────────┐
│  MCP Client  │
└──────┬───────┘
       │ stdio
       │
┌──────▼───────────────────────┐
│  Prometheus MCP Server       │
│  - MCP Tools                 │
│  - Metric Registry           │
└──────┬───────────────────────┘
       │
       │ HTTP :2112/metrics
       │
┌──────▼───────────────────────┐
│  Prometheus Scraper          │
└──────────────────────────────┘
```

## Teknolojiler

- Go 1.25+
- [mcp-go](https://github.com/mark3labs/mcp-go) - MCP protokolü için Go implementasyonu
- [prometheus/client_golang](https://github.com/prometheus/client_golang) - Prometheus client kütüphanesi

## Lisans

MIT

# prommcp
