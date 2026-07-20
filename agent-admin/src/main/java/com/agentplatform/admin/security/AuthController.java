package com.agentplatform.admin.security;

import org.springframework.beans.factory.annotation.Value;
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty;
import org.springframework.http.HttpStatus;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;

import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * 本地/演示用换票端点。生产应关闭 {@code agent.security.dev-login-enabled}，改接 IdP。
 * 密码仅用于签发 JWT，不会写入日志。
 */
@RestController
@RequestMapping("/api/v1/auth")
@ConditionalOnProperty(name = "agent.security.dev-login-enabled", havingValue = "true", matchIfMissing = true)
public class AuthController {

    private final JwtService jwtService;
    private final PasswordEncoder passwordEncoder;
    private final Map<String, DevUser> users;

    public AuthController(
            JwtService jwtService,
            PasswordEncoder passwordEncoder,
            @Value("${agent.security.dev-users.admin-password:admin}") String adminPassword,
            @Value("${agent.security.dev-users.developer-password:developer}") String developerPassword,
            @Value("${agent.security.dev-users.viewer-password:viewer}") String viewerPassword) {
        this.jwtService = jwtService;
        this.passwordEncoder = passwordEncoder;
        this.users = Map.of(
                "admin", new DevUser(passwordEncoder.encode(adminPassword), List.of(PlatformRole.ADMIN)),
                "developer", new DevUser(passwordEncoder.encode(developerPassword), List.of(PlatformRole.DEVELOPER)),
                "viewer", new DevUser(passwordEncoder.encode(viewerPassword), List.of(PlatformRole.VIEWER))
        );
    }

    @PostMapping("/token")
    public Map<String, Object> token(@RequestBody TokenRequest req) {
        if (req == null || req.username() == null || req.password() == null) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "username/password 必填");
        }
        String username = req.username().trim().toLowerCase(Locale.ROOT);
        DevUser user = users.get(username);
        if (user == null || !passwordEncoder.matches(req.password(), user.passwordHash())) {
            throw new ResponseStatusException(HttpStatus.UNAUTHORIZED, "invalid_credentials");
        }
        String token = jwtService.issueToken(username, user.roles());
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("access_token", token);
        body.put("token_type", "Bearer");
        body.put("roles", user.roles().stream().map(Enum::name).toList());
        return body;
    }

    public record TokenRequest(String username, String password) {}

    private record DevUser(String passwordHash, List<PlatformRole> roles) {}
}
