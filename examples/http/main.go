package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/httpx"
)

func main() {
	// Load configuration
	cfg, err := config.Load("../config-example.yml")
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Example 1: Using HTTP transport configuration
	fmt.Printf("HTTP Transport Config:\n")
	fmt.Printf("- MaxIdleConns: %d\n", cfg.HTTPTransport.MaxIdleConns)
	fmt.Printf("- IdleConnTimeout: %s\n", cfg.HTTPTransport.IdleConnTimeout)
	fmt.Printf("- TLSHandshakeTimeout: %s\n", cfg.HTTPTransport.TLSHandshakeTimeout)
	fmt.Printf("- ExpectContinueTimeout: %s\n", cfg.HTTPTransport.ExpectContinueTimeout)
	fmt.Printf("- MaxIdleConnsPerHost: %d\n", cfg.HTTPTransport.MaxIdleConnsPerHost)

	// Create HTTP client with transport configuration
	transport := httpx.NewTransport(
		nil, // TLS config (using default)
		nil, // Proxy function (using default)
		&cfg.HTTPTransport,
	)

	// Parse timeout
	timeout, err := time.ParseDuration(cfg.Timeout)
	if err != nil {
		log.Printf("Failed to parse timeout: %v", err)
		timeout = 30 * time.Second // fallback
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}

	// Example 2: Using service hosts configuration
	fmt.Println("\nService Hosts Configuration:")
	for _, host := range cfg.ServiceHosts {
		fmt.Printf("- %s: %s (Priority: %d, Timeout: %s)\n",
			host.Name, host.BaseURL, host.Priority, host.Timeout)
	}

	// Example 3: Using service base URLs
	fmt.Println("\nService Base URLs:")
	for name, baseURL := range cfg.ServiceBaseURLs {
		fmt.Printf("- %s: %s\n", name, baseURL)
	}

	// Example 4: Making a request with retry configuration
	fmt.Println("\nMaking a request with retry configuration:")
	fmt.Printf("- Retry count: %d\n", cfg.Retry)
	fmt.Printf("- Retry base delay: %s\n", cfg.RetryBase)
	fmt.Printf("- Retry max delay: %s\n", cfg.RetryMaxDelay)
	if cfg.RetryJitter != nil {
		fmt.Printf("- Retry jitter: %f\n", *cfg.RetryJitter)
	}

	// Create a request to a service using service hosts
	serviceName := "billing-api"
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Find the highest-priority host for the service (lowest Priority wins)
	var selectedHost *config.ServiceHostConfig
	for _, host := range cfg.ServiceHosts {
		if host.Name == serviceName {
			if selectedHost == nil || host.Priority < selectedHost.Priority {
				selectedHost = &host
			}
		}
	}

	if selectedHost != nil {
		fmt.Printf("\nSelected host for %s: %s\n", serviceName, selectedHost.BaseURL)

		// Create a request to the selected host
		req, err := http.NewRequestWithContext(ctx, "GET", selectedHost.BaseURL+"/health", nil)
		if err != nil {
			log.Printf("Failed to create request: %v", err)
			return
		}

		// Make the request
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("Request failed: %v", err)
		} else {
			fmt.Printf("Request succeeded with status: %s\n", resp.Status)
			resp.Body.Close()
		}
	} else {
		fmt.Printf("\nNo hosts found for service: %s\n", serviceName)
	}

	// Example 5: Using proxy configuration
	if cfg.Proxy != "" {
		fmt.Printf("\nProxy configuration: %s\n", cfg.Proxy)
		proxyURL, err := url.Parse(cfg.Proxy)
		if err != nil {
			log.Printf("Failed to parse proxy URL: %v", err)
		} else {
			transport.Proxy = http.ProxyURL(proxyURL)
			fmt.Println("Proxy configured for HTTP client")
		}
	}
}
