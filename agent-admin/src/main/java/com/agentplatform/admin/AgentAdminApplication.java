package com.agentplatform.admin;

import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.scheduling.annotation.EnableScheduling;

@SpringBootApplication
@EnableScheduling
public class AgentAdminApplication {
    public static void main(String[] args) {
        SpringApplication.run(AgentAdminApplication.class, args);
    }
}
