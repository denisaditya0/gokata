# Environment Management Patterns in Testing Frameworks

**Research Date**: December 25, 2026
**Purpose**: Understand how popular testing frameworks handle multiple environments and configuration management

---

## Executive Summary

Most testing frameworks use **one of two approaches** for environment management:

1. **Single Runner with Environment Switching** (Most Common)
   - One test runner executable
   - Configuration switches based on environment selection
   - Environment variables or CLI flags control which environment to use

2. **Multiple Test Suites/Projects** (Runner Separation)
   - Separate runner instances per environment
   - Each environment has its own configuration
   - Often used for distinct environments (e.g., dev vs prod)

---

## Framework Analysis

### E2E Testing

#### Cypress
**Approach**: Single config with environment switching
**Configuration**:
```javascript
// cypress.config.js
module.exports = defineConfig({
  env: {
    login_url: '/login',
    products_url: '/products',
  }
})
```
**Multi-environment**:
```json
// cypress.development.json
{
  "baseUrl": "https://localhost:9006",
  "env": { "environment": "development" }
}
```
**Key Points**:
- Environment variables set in config under `env` key
- Separate config files for each environment (JSON)
- Access via `Cypress.env('key')` during tests

#### Playwright
**Approach**: Single config with runtime switching
**Configuration**:
```typescript
// playwright.config.ts
const environments = {
  local: 'http://localhost:4181',
  staging: process.env.STAGING_BASE_URL,
  production: process.env.PRODUCTION
}
export default defineConfig({
  use: {
    baseURL: environments[process.env.ENV || 'local']
  }
})
```
**Key Points**:
- Single config file with environment map
- Switch via `ENV` environment variable
- Supports both flags and named map approach
- dotenv integration for `.env` files

#### Selenium WebDriver
**Approach**: Single runner with property files
**Configuration**:
```java
@Sources({
    "classpath:qa.properties"
})
public interface Environment extends Config {
    String url();
    String username();
    String password();
    @Key("db.hostname") String getDBHostname();
}

Environment testEnvironment = ConfigFactory.create(Environment.class);
```
**Key Points**:
- Java interfaces with property file mapping
- ConfigFactory for dynamic config loading
- System properties (`-DENV=qa|uat|prod`) for switching
- Base classes share environment config across tests

---

### Load Testing

#### k6
**Approach**: Single runner with CLI env flags
**Configuration**:
```javascript
import http from 'k6/http';
export default function () {
  const res = http.get(`http://${__ENV.MY_HOSTNAME}/`);
  sleep(1);
}
```
**Execution**:
```bash
k6 run script.js -e MY_HOSTNAME=staging.example.com
```
**Key Points**:
- CLI flags (`-e/--env`) pass variables to scripts
- Uses `__ENV.VAR_NAME` syntax in scripts
- No separate config files needed

---

### API Testing

#### Rest Assured
**Approach**: Single runner with JVM properties
**Configuration**:
```java
@TestInstance(TestInstance.Lifecycle.PER_CLASS)
public abstract class BaseApiTest {
    protected static RequestSpecification spec;

    @BeforeAll
    void setUpSpec() {
        String env = System.getProperty("ENV", "qa");
        String baseUrl = switch (env) {
            case "qa"   -> "https://opencart-qa.example.com";
            case "uat"  -> "https://opencart-uat.example.com";
            case "prod" -> "https://opencart.example.com";
            default    -> "https://opencart-qa.example.com";
        };
        // Build spec with baseUrl
    }
}
```
**Execution**:
```bash
java -DENV=prod -jar tests.jar
```
**Key Points**:
- JVM properties control environment
- Switch statement in setup for baseUrl
- Base class pattern for sharing config
- Properties files as alternative

---

### Unit/Integration Testing

#### pytest (Python)
**Approach**: Single runner with config files and env vars
**Configuration**:
```toml
# pyproject.toml
[tool.pytest_env]
DB_HOST = "prod-db"
DB_PORT = "5432"

# tests_integration/pytest.toml
[pytest_env]
DB_HOST = "test-db"
DB_PORT = "5433"
```
**Execution**:
```bash
pytest -c tests_integration/pytest.toml
```
**Key Points**:
- Subdirectory configs override parent
- pytest-env plugin for environment variables
- python-dotenv for `.env` file loading
- TOML configuration format

#### Jest (JavaScript)
**Approach**: Single runner with projects array
**Configuration**:
```json
{
  "projects": [
    "<rootDir>/client",
    "<rootDir>/server",
    "<rootDir>/configs/jest.js"
  ]
}
```
**Key Points**:
- `projects` array for multiple test suites
- Separate config files per project
- Can target different environments per suite
- `@jest-environment` docblock for file-level switching

#### TestNG (Java)
**Approach**: Single runner with XML parameters
**Configuration**:
```java
@Test
@Parameters({"environment", "browser"})
public void launchApplication(String browser, String environment) {
    System.out.println("Browser: " + browser);
    System.out.println("Environment: " + environment);
}
```
**XML**:
```xml
<suite name="WebSuite">
  <parameter name="browser" value="chrome"/>
  <parameter name="environment" value="QA"/>
  <test name="ChromeOnQA">
    <classes>
      <class name="tests.EnvironmentTest"/>
    </classes>
  </test>
</suite>
```
**Execution**:
```bash
mvn test -Dtest.env=PROD -Dtest.url=http://prod.example.com
```
**Key Points**:
- `@Parameters` annotation receives XML parameters
- testng.xml defines parameters per test
- Maven system properties override XML
- System properties passed to tests

#### JUnit (Java)
**Approach**: Single runner with system properties
**Configuration**:
```java
public class BoGeneralTest extends TestCase {
    protected static Properties systemProps;
    String url = systemProps.getProperty("Url");

    final static String appConfigPath = System.getProperty("appConfig");

    static {
        systemProps = new Properties();
        try {
            systemProps.load(new FileReader(new File(appConfigPath)));
        } catch (Exception e) {
            e.printStackTrace();
        }
    }
}
```
**Execution**:
```bash
java -DappConfig=src/test/resources/integration.environment.properties -jar tests.jar
```
**Conditional Execution**:
```java
@Test
@EnabledIfEnvironmentVariable(named = "CAFE_ENV", matches = "production")
void testOnProductionEnv() {
    // Only runs if CAFE_ENV=production
}
```
**Key Points**:
- JVM system properties (`-D`) pass config paths
- Properties files per environment
- JUnit Pioneer for env var manipulation
- Conditional annotations for environment-based filtering

#### Mocha (JavaScript)
**Approach**: Single runner with process.env
**Configuration**:
```javascript
// package.json
"scripts": {
  "test": "NODE_ENV=test mocha",
  "dev": "NODE_ENV=dev mocha",
  "prod": "NODE_ENV=prod mocha"
}
```
**Test**:
```javascript
const config = process.env.NODE_ENV === 'test'
  ? require('../Config/testConfig-test')
  : require('../Config/testConfig-dev');
```
**Execution**:
```bash
NODE_ENV=test mocha ./test/**/*.js
```
**Key Points**:
- NODE_ENV variable controls environment
- dotenv for `.env` file loading
- Separate test scripts per environment
- process.env access in test code

#### RSpec (Ruby)
**Approach**: Single runner with shared contexts
**Configuration**:
```ruby
shared_context "running in development" do
  meta_for do
    domain      'just.a.domain.com'
    dns_servers ['12.88.129.19', '192.168.42.155']
    env       'd'
  end
end

describe "MyFeature" do
  include_context "running in development"

  it 'works' do
    expect(domain).to eq('just.a.domain.com')
  end
end
```
**Environment Stubbing**:
```ruby
RSpec.configure { |config|
  config.include_context "with stubbed env"
}

stub_env("FOO" => "bar")
```
**Key Points**:
- shared_context for environment definitions
- Metadata-based environment selection
- ENV stubbing for test-level isolation
- Around hooks for env restoration

---

### BDD Testing

#### Cucumber (Gherkin)
**Approach**: Code-based switching, no Gherkin-level env support
**Configuration**:
```gherkin
# Feature file (no environment switching possible here)
Feature: Login
  Scenario Outline: User login
    Given user is on login page
    When user enters "<username>" and "<password>"
    Then user should be logged in

    Examples:
      | username | password |
      | user1    | pass1    |
```
**Code**:
```java
String env = System.getProperty("ENV", "qa");
switch (env) {
  case "qa":
    baseUrl = "https://qa.example.com";
    break;
  case "prod":
    baseUrl = "https://example.com";
    break;
}
```
**Key Points**:
- Cannot do environment switching in Gherkin files
- Must switch in step definitions or before hooks
- Create scenarios per environment or use tags
- Environment-specific step implementations

---

## Common Patterns

### 1. Environment Variable Interpolation

Most frameworks support environment variable interpolation:

- **${VAR} syntax**: Cypress, gokata design
- **process.env**: Node.js ecosystem (Mocha, Playwright)
- **JVM properties**: Java ecosystem (TestNG, JUnit)
- **__ENV.VAR_NAME**: k6

### 2. Configuration File Formats

| Format | Frameworks | Use Case |
|--------|-----------|----------|
| YAML/JSON | Playwright, Cypress, Jest | Complex configs, readability |
| TOML | pytest | Python ecosystem |
| Properties | Selenium, Rest Assured, TestNG | Java ecosystem |
| .env files | Mocha, pytest-dotenv | Simple key-value pairs |

### 3. Runner Separation vs Single Runner

**Runner Separation** (Multiple Suites):
- Jest: `projects` array
- pytest: Subdirectory configs
- Cypress: Separate config files
- **Pros**: Clear environment boundaries, isolated configs
- **Cons**: More complex, duplicate test code

**Single Runner** (Environment Switching):
- Most frameworks use this
- Playwright, Mocha, TestNG, pytest
- **Pros**: Simple, DRY, single test codebase
- **Cons**: Config complexity, potential coupling

### 4. Configuration Injection Points

| Framework | Injection Point | Example |
|-----------|----------------|---------|
| TestNG | `@Parameters` annotation | `@Parameters({"environment"})` |
| pytest | Config files, env vars | `pytest.toml`, `-e DB_HOST=test-db` |
| Jest | `projects` array | Separate config files |
| Mocha | process.env.NODE_ENV | `NODE_ENV=test mocha` |
| Playwright | Runtime env var | `process.env.ENV` |
| JUnit | JVM system properties | `-DappConfig=qa.properties` |

### 5. Hooks for Customization

| Framework | Hook Type | Use Case |
|-----------|-----------|----------|
| Cypress | config hook | `before:run` for env setup |
| Playwright | use hook | `use: { baseURL }` |
| RSpec | around(:each) | ENV restoration |
| TestNG | `@BeforeSuite` | Config loading |
| pytest | fixtures | Env-specific fixtures |

---

## Best Practices

### From Popular Frameworks

1. **Use environment variables for flexibility**
   - CLI flags override config
   - Secrets in env, not in code
   - Can be set in CI/CD pipelines

2. **Single source of truth for environment config**
   - One config file per environment
   - Environment-specific files override defaults
   - Use config inheritance/merging

3. **Base classes/factories for sharing config**
   - Selenium: BaseApiTest
   - Rest Assured: Base test class
   - TestNG: Base class with `@BeforeSuite`
   - Reduces duplication

4. **Configuration file format matters**
   - YAML/JSON: More readable, better for complex configs
   - Properties: Simple, Java ecosystem standard
   - TOML: Modern, Python ecosystem
   - .env: Simple key-value, dotenv integration

5. **Separate secrets from configs**
   - Never commit secrets to version control
   - Use environment variables or secret management
   - CI/CD inject secrets at runtime

6. **Use metadata/tags for selective execution**
   - Jest: `@jest-environment` docblock
   - RSpec: shared_context with metadata
   - TestNG: `@Parameters` with defaults
   - JUnit: Conditional annotations

7. **Provide good defaults**
   - Default environment in config
   - Fallback values in tests
   - Clear error messages for missing config

---

## Recommendations for gokata

Based on the research, gokata should:

### 1. Single Runner with Environment Switching
- Most teams find this simpler and more maintainable
- One test codebase, multiple environments
- Environment switching via CLI flags or env vars

### 2. YAML as Portal to ENV Level
- Aligns with current design
- Clear environment mapping in YAML
- Use `${VAR}` syntax for interpolation

### 3. Config File + Environment Variables
- **YAML**: Provides defaults and structure
- **ENV vars**: Allow overrides at runtime
- **Hooks**: Provide advanced customization
- Matches Playwright and Cypress patterns

### 4. Named Environments
- Clear naming: `local`, `dev`, `staging`, `prod`
- Explicit mapping in config
- Easy to understand and maintain

### 5. Hooks for Customization
- `before:run` or `beforeSuite` equivalent
- Allow per-environment setup/teardown
- Support for secrets, DB connections, etc.

### 6. Metadata/Tags Support
- Allow selective environment execution
- Tag-based filtering (e.g., `@prod`, `@staging`)
- Improves test suite flexibility

### 7. Base Classes/Factories
- Shared environment config across tests
- Reduces duplication
- Consistent test setup

---

## Comparison Table

| Framework | Runner Type | Config Format | Env Switching | Best For |
|-----------|-------------|---------------|---------------|----------|
| Cypress | Single | JSON/YAML | Separate files | E2E |
| Playwright | Single | TypeScript/JSON | Runtime flags | E2E |
| k6 | Single | JS | CLI flags | Load testing |
| Rest Assured | Single | Properties | JVM props | API |
| pytest | Single | TOML/INI | Config files | Unit/Integration |
| Jest | Multiple | JSON | Projects array | Unit/Integration |
| TestNG | Single | XML | XML params | Unit/Integration |
| JUnit | Single | Properties | JVM props | Unit/Integration |
| Mocha | Single | JS | process.env | Unit |
| RSpec | Single | Ruby | Shared contexts | BDD |
| Cucumber | Single | Gherkin | Code-based | BDD |

---

## Conclusion

The most common pattern across all frameworks is **single runner with environment switching**, typically controlled by:

1. **Environment variables** (most flexible)
2. **CLI flags** (easy to override)
3. **Configuration files** (defaults and structure)

**gokata's current design aligns with best practices**:

- YAML config for defaults
- `${VAR}` interpolation for flexibility
- Hooks for customization
- Named environments
- Base classes for sharing config

This approach provides the right balance of simplicity, flexibility, and maintainability for most teams.

---

## References

- [Cypress Environment Variables](https://docs.cypress.io/app/references/environment-variables)
- [Playwright Parameterize Tests](https://playwright.dev/docs/test-parameterize)
- [k6 Environment Variables](https://grafana.com/docs/k6/latest/using-k6/environment-variables)
- [pytest-env](https://github.com/pytest-dev/pytest-env)
- [Jest Projects](https://jestjs.io/docs/en/configuration#projects-arraystring--projectconfig)
- [TestNG Parameters](https://testng.org/doc/documentation-main.html#parameters)
- [JUnit Environment Variables](https://junit-pioneer.org/docs/environment-variables)
