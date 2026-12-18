// Starts Swagger UI on the API description this server publishes (a separate file: the page's content-security
// policy allows scripts only from this site, never inline).
window.ui = SwaggerUIBundle({
  url: '/api/v1/openapi.json',
  dom_id: '#swagger-ui',
  deepLinking: true,
  persistAuthorization: false, // the key is kept in memory only, never in the browser's storage
  tryItOutEnabled: false,
  displayRequestDuration: true,
  docExpansion: 'list',
  defaultModelsExpandDepth: 0,
  requestInterceptor: (req) => {
    req.credentials = 'omit'; // the key is the only credential: what works here is what works for a script
    return req;
  },
});
