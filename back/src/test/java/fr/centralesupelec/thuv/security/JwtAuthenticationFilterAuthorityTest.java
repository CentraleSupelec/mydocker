package fr.centralesupelec.thuv.security;

import com.auth0.jwt.JWT;
import com.auth0.jwt.algorithms.Algorithm;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.CourseStatus;
import fr.centralesupelec.thuv.model.Role;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.security.dtos.TokenOrigin;
import jakarta.servlet.FilterChain;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.mock.web.MockHttpServletRequest;
import org.springframework.mock.web.MockHttpServletResponse;
import org.springframework.security.core.Authentication;
import org.springframework.security.core.GrantedAuthority;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.security.core.userdetails.UserDetails;
import org.springframework.security.core.userdetails.UserDetailsService;
import org.springframework.security.web.context.SecurityContextRepository;
import org.springframework.test.util.ReflectionTestUtils;

import java.time.LocalDateTime;
import java.util.Date;
import java.util.List;
import java.util.Optional;
import java.util.Set;
import java.util.UUID;
import java.util.stream.Collectors;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * Authorities are re-read from the database on every request, so the origin a token was issued from
 * is what decides whether privileged authority applies - not the role the account happens to hold
 * by the time the token is used.
 */
class JwtAuthenticationFilterAuthorityTest {
    private static final String TOKEN = "a.b.c";
    private static final String SECRET = "authority-test-secret-0123456789-abcdef";
    private static final String OPEN_COURSE_UUID = "7b2e4f1a-0000-4000-8000-000000000002";

    private JwtTokenProvider tokenProvider;
    private JwtAuthenticationFilter filter;

    @BeforeEach
    void setUp() {
        tokenProvider = mock(JwtTokenProvider.class);
        UserDetailsService userDetailsService = mock(UserDetailsService.class);

        Role admin = new Role();
        admin.setName("ROLE_ADMIN");
        Role user = new Role();
        user.setName("ROLE_USER");
        MyUserDetails userDetails = new MyUserDetails(List.of(admin, user), "someone", 1L, true);

        when(tokenProvider.validateToken(TOKEN)).thenReturn(true);
        when(tokenProvider.getUsernameFromJWT(TOKEN)).thenReturn("someone");
        when(userDetailsService.loadUserByUsername("someone")).thenReturn(userDetails);

        filter = new JwtAuthenticationFilter();
        ReflectionTestUtils.setField(filter, "tokenProvider", tokenProvider);
        ReflectionTestUtils.setField(filter, "userDetailsService", userDetailsService);
        ReflectionTestUtils.setField(filter, "securityContextRepository", mock(SecurityContextRepository.class));
    }

    @AfterEach
    void tearDown() {
        SecurityContextHolder.clearContext();
    }

    private Set<String> principalAuthoritiesForOrigin(String origin) throws Exception {
        authoritiesForOrigin(origin);
        UserDetails principal = (UserDetails) SecurityContextHolder
                .getContext()
                .getAuthentication()
                .getPrincipal();
        return principal
                .getAuthorities()
                .stream()
                .map(GrantedAuthority::getAuthority)
                .collect(Collectors.toSet());
    }

    private Set<String> authoritiesForOrigin(String origin) throws Exception {
        when(tokenProvider.getOriginFromJWT(TOKEN)).thenReturn(origin);
        MockHttpServletRequest request = new MockHttpServletRequest();
        request.addHeader("Authorization", "Bearer " + TOKEN);
        filter.doFilter(request, new MockHttpServletResponse(), mock(FilterChain.class));
        Authentication authentication = SecurityContextHolder.getContext().getAuthentication();
        return authentication
                .getAuthorities()
                .stream()
                .map(GrantedAuthority::getAuthority)
                .collect(Collectors.toSet());
    }

    @Test
    void ourOwnProvidersKeepPrivilegedAuthority() throws Exception {
        assertTrue(authoritiesForOrigin(TokenOrigin.CAS.toString()).contains("ROLE_ADMIN"));
        SecurityContextHolder.clearContext();
        assertTrue(authoritiesForOrigin(TokenOrigin.OIDC.toString()).contains("ROLE_ADMIN"));
    }

    @Test
    void federatedOriginsLosePrivilegedAuthorityButKeepTheRest() throws Exception {
        Set<String> authorities = authoritiesForOrigin(TokenOrigin.LTI.toString());
        assertFalse(authorities.contains("ROLE_ADMIN"));
        assertEquals(Set.of("ROLE_USER"), authorities);
    }

    @Test
    void magicLinkLosesPrivilegedAuthority() throws Exception {
        // A magic-link session authenticates only while its course's external access is open, so
        // this token names an open course. A real provider reads the claim; the mock above cannot.
        Course open = new Course();
        open.setStatus(CourseStatus.READY);
        open.setExternalAccess(true);
        open.setExternalAccessExpirationDate(LocalDateTime.now().plusDays(1));
        CourseRepository courseRepository = mock(CourseRepository.class);
        when(courseRepository.findByUuid(UUID.fromString(OPEN_COURSE_UUID))).thenReturn(Optional.of(open));
        ReflectionTestUtils.setField(filter, "courseRepository", courseRepository);
        ReflectionTestUtils.setField(filter, "tokenProvider", new JwtTokenProvider(SECRET, 3_600_000));
        String token = JWT.create()
                .withIssuer("thuv")
                .withIssuedAt(new Date(System.currentTimeMillis() - 60_000))
                .withExpiresAt(new Date(System.currentTimeMillis() + 600_000))
                .withSubject("someone")
                .withClaim("email", "someone@example.org")
                .withClaim("origin", TokenOrigin.MAGIC_LINK.toString())
                .withClaim("courseUuid", OPEN_COURSE_UUID)
                .sign(Algorithm.HMAC256(SECRET));

        MockHttpServletRequest request = new MockHttpServletRequest();
        request.addHeader("Authorization", "Bearer " + token);
        filter.doFilter(request, new MockHttpServletResponse(), mock(FilterChain.class));
        Authentication authentication = SecurityContextHolder.getContext().getAuthentication();

        assertNotNull(authentication, "a magic-link session on an open course must authenticate");
        Set<String> authorities = authentication
                .getAuthorities()
                .stream()
                .map(GrantedAuthority::getAuthority)
                .collect(Collectors.toSet());
        assertFalse(authorities.contains("ROLE_ADMIN"));
    }

    @Test
    void aMissingOriginClaimFailsClosed() throws Exception {
        assertFalse(authoritiesForOrigin(null).contains("ROLE_ADMIN"));
    }

    @Test
    void anUnrecognisedOriginFailsClosed() throws Exception {
        assertFalse(authoritiesForOrigin("SOMETHING_ELSE").contains("ROLE_ADMIN"));
    }

    @Test
    void thePrincipalItselfLosesPrivilegedRolesOnAFederatedOrigin() throws Exception {
        // Permission services read principal.getAuthorities(), not the authentication's, so the
        // principal has to carry the effective roles or those decisions stay reachable.
        Set<String> authorities = principalAuthoritiesForOrigin(TokenOrigin.LTI.toString());
        assertFalse(authorities.contains("ROLE_ADMIN"));
        assertEquals(Set.of("ROLE_USER"), authorities);
    }

    @Test
    void thePrincipalFailsClosedOnAMissingOrigin() throws Exception {
        assertFalse(principalAuthoritiesForOrigin(null).contains("ROLE_ADMIN"));
    }

    @Test
    void thePrincipalKeepsPrivilegedRolesThroughOurOwnProviders() throws Exception {
        assertTrue(principalAuthoritiesForOrigin(TokenOrigin.CAS.toString()).contains("ROLE_ADMIN"));
    }
}
