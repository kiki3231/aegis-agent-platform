package com.agentplatform.admin.security;

import jakarta.servlet.DispatcherType;
import jakarta.servlet.http.HttpServletResponse;

import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.http.HttpMethod;
import org.springframework.security.config.Customizer;
import org.springframework.security.config.annotation.method.configuration.EnableMethodSecurity;
import org.springframework.security.config.annotation.web.builders.HttpSecurity;
import org.springframework.security.config.annotation.web.configuration.EnableWebSecurity;
import org.springframework.security.config.http.SessionCreationPolicy;
import org.springframework.security.crypto.bcrypt.BCryptPasswordEncoder;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.security.web.SecurityFilterChain;
import org.springframework.security.web.authentication.UsernamePasswordAuthenticationFilter;

@Configuration
@EnableWebSecurity
@EnableMethodSecurity
public class SecurityConfig {

    @Bean
    PasswordEncoder passwordEncoder() {
        return new BCryptPasswordEncoder();
    }

    @Bean
    SecurityFilterChain securityFilterChain(HttpSecurity http, JwtAuthenticationFilter jwtFilter) throws Exception {
        http
                .csrf(csrf -> csrf.disable())
                .cors(Customizer.withDefaults())
                .sessionManagement(s -> s.sessionCreationPolicy(SessionCreationPolicy.STATELESS))
                .exceptionHandling(errors -> errors.authenticationEntryPoint((request, response, exception) -> {
                    response.setStatus(HttpServletResponse.SC_UNAUTHORIZED);
                    response.setContentType("application/json");
                    response.getWriter().write("{\"error\":\"unauthorized\"}");
                }))
                .authorizeHttpRequests(auth -> auth
                        .dispatcherTypeMatchers(DispatcherType.ERROR, DispatcherType.ASYNC).permitAll()
                        .requestMatchers("/", "/index.html", "/debug.html", "/favicon.ico", "/favicon.svg", "/assets/**", "/static/**").permitAll()
                        .requestMatchers("/actuator/health", "/actuator/info", "/actuator/prometheus").permitAll()
                        .requestMatchers(HttpMethod.POST, "/api/v1/auth/token").permitAll()
                        // VIEWER：只读；DEVELOPER：变更；ADMIN：发布（方法级再收紧）
                        .requestMatchers(HttpMethod.GET, "/api/v1/agents/**", "/api/v1/tools/**", "/api/v1/mcp-servers/**")
                        .hasAnyRole("VIEWER", "DEVELOPER", "ADMIN")
                        .requestMatchers(HttpMethod.POST, "/api/v1/chat", "/api/v1/chat/confirm", "/api/v1/sessions/*/cancel")
                        .hasAnyRole("DEVELOPER", "ADMIN")
                        .requestMatchers(HttpMethod.GET, "/api/v1/knowledge-bases", "/api/v1/knowledge-bases/**")
                        .hasAnyRole("VIEWER", "DEVELOPER", "ADMIN")
                        .requestMatchers(HttpMethod.POST, "/api/v1/knowledge-bases", "/api/v1/knowledge-bases/**")
                        .hasAnyRole("DEVELOPER", "ADMIN")
                        .requestMatchers(HttpMethod.POST, "/api/v1/agents", "/api/v1/tools", "/api/v1/mcp-servers")
                        .hasAnyRole("DEVELOPER", "ADMIN")
                        .requestMatchers(HttpMethod.DELETE, "/api/v1/mcp-servers/**")
                        .hasAnyRole("DEVELOPER", "ADMIN")
                        .requestMatchers(HttpMethod.PUT, "/api/v1/agents/**")
                        .hasAnyRole("DEVELOPER", "ADMIN")
                        .requestMatchers(HttpMethod.POST, "/api/v1/agents/*/publish")
                        .hasRole("ADMIN")
                        .anyRequest().authenticated()
                )
                .httpBasic(basic -> basic.disable())
                .formLogin(form -> form.disable())
                .addFilterBefore(jwtFilter, UsernamePasswordAuthenticationFilter.class);
        return http.build();
    }
}
